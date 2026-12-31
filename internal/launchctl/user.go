package launchctl

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"howett.net/plist"

	"launchpal/internal/plistutil"
	"launchpal/internal/rotation"
)

func guiDomain() string {
	return fmt.Sprintf("gui/%d", os.Getuid())
}

// serviceTarget builds a launchctl service-target of the form
// `<domain>/<label>`. An empty label is rejected: `launchctl bootout gui/<uid>/`
// is interpreted as the whole gui/<uid> domain-target, which unloads every
// user LaunchAgent and collapses the desktop session (requiring re-login).
func serviceTarget(domain, label string) (string, error) {
	if label == "" {
		return "", fmt.Errorf("service label is empty; refusing to build launchctl target that would unload the whole %s domain", domain)
	}
	return domain + "/" + label, nil
}

// UserManager manages user LaunchAgents in ~/Library/LaunchAgents
type UserManager struct {
	launchAgentsPath string
}

// NewUserManager creates a new UserManager
func NewUserManager() *UserManager {
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.Getenv("HOME")
	}
	return &UserManager{
		launchAgentsPath: filepath.Join(home, "Library", "LaunchAgents"),
	}
}

// getLaunchAgentsPath returns the path to the LaunchAgents directory
func (m *UserManager) getLaunchAgentsPath() string {
	return m.launchAgentsPath
}

// plistData represents the structure of a LaunchAgent plist file
type plistData struct {
	Label                 string            `plist:"Label"`
	Program               string            `plist:"Program"`
	ProgramArguments      []string          `plist:"ProgramArguments"`
	UserName              string            `plist:"UserName"`
	RunAtLoad             bool              `plist:"RunAtLoad"`
	KeepAlive             interface{}       `plist:"KeepAlive"`
	ThrottleInterval      *int              `plist:"ThrottleInterval"`
	StartCalendarInterval interface{}       `plist:"StartCalendarInterval"`
	StartInterval         int               `plist:"StartInterval"`
	EnvironmentVariables  map[string]string `plist:"EnvironmentVariables"`
	StandardOutPath       string            `plist:"StandardOutPath"`
	StandardErrorPath     string            `plist:"StandardErrorPath"`
	WorkingDirectory      string            `plist:"WorkingDirectory"`
	WakeSystem            bool              `plist:"WakeSystem"`
	AbandonProcessGroup   any               `plist:"AbandonProcessGroup"` // Ignore non-boolean values without rejecting the plist.
	Sockets               any               `plist:"Sockets"`
	InetdCompatibility    any               `plist:"inetdCompatibility"`
}

// List returns all services in ~/Library/LaunchAgents
func (m *UserManager) List() ([]Service, error) {
	path := m.getLaunchAgentsPath()

	// Create directory if it doesn't exist
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return []Service{}, nil
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read LaunchAgents directory: %w", err)
	}

	// Batch-fetch all service statuses with a single launchctl list call
	statusMap := getBatchServiceStatus()

	services := []Service{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".plist") {
			continue
		}

		name := strings.TrimSuffix(entry.Name(), ".plist")
		if strings.EqualFold(name, rotation.AgentLabel) {
			continue
		}
		service, err := m.getWithStatus(name, statusMap)
		if err != nil {
			continue
		}
		services = append(services, *service)
	}

	return services, nil
}

// Get returns a single service by name
func (m *UserManager) Get(name string) (*Service, error) {
	if err := validateUserName(name); err != nil {
		return nil, err
	}
	return m.getWithStatus(name, nil)
}

// getWithStatus returns a service, using pre-fetched statusMap if provided.
// Status/PID/StatusConfidence are resolved by the switch below: an empty
// Label short-circuits to StatusUnknown/ConfidenceUnverified without
// querying launchd (see the comment on that switch for the full rationale).
func (m *UserManager) getWithStatus(name string, statusMap map[string]serviceStatus) (*Service, error) {
	plistPath := filepath.Join(m.getLaunchAgentsPath(), name+".plist")

	data, err := os.ReadFile(plistPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read plist file: %w", err)
	}

	var pd plistData
	_, err = plist.Unmarshal(data, &pd)
	if err != nil {
		return nil, fmt.Errorf("failed to parse plist: %w", err)
	}

	service := &Service{
		Name:             name,
		Label:            pd.Label,
		Path:             plistPath,
		Program:          pd.Program,
		Arguments:        pd.ProgramArguments,
		RunAtLoad:        pd.RunAtLoad,
		Environment:      pd.EnvironmentVariables,
		StdoutPath:       pd.StandardOutPath,
		StderrPath:       pd.StandardErrorPath,
		WorkingDir:       pd.WorkingDirectory,
		Type:             ServiceTypeUser,
		ReadOnly:         false,
		PlistFormat:      plistutil.DetectFormat(data),
		StatusConfidence: ConfidenceVerified,
	}

	service.KeepAlive = parseKeepAlive(pd.KeepAlive)
	service.ThrottleInterval = pd.ThrottleInterval
	service.WakeSystem = pd.WakeSystem
	service.AbandonProcessGroup, _ = pd.AbandonProcessGroup.(bool)
	service.SocketActivation = parseSocketActivation(pd.Sockets, pd.InetdCompatibility)
	service.Schedule = parseSchedule(pd.StartCalendarInterval, pd.StartInterval)

	// Status and PID come exclusively from what launchd reports for this
	// label, so the batch (List) and single-service (Get) paths classify an
	// unchanged job identically. An empty Label is never queried: launchd
	// cannot load such a job, so neither path can attribute a state to it.
	switch {
	case pd.Label == "":
		// Matches the system domain's pairing (status_detect.go returns
		// StatusUnknown with ConfidenceUnverified): we never queried launchd,
		// so nothing here is verified.
		service.Status = StatusUnknown
		service.StatusConfidence = ConfidenceUnverified
	case statusMap != nil:
		// Use the pre-fetched batch status when available.
		if s, ok := statusMap[pd.Label]; ok {
			service.Status = s.status
			service.PID = s.pid
		} else {
			service.Status = StatusStopped
		}
	default:
		service.Status, service.PID = getServiceStatus(pd.Label)
	}

	return service, nil
}

// parseSchedule converts plist calendar interval or start interval to ScheduleConfig
func parseSchedule(calendarInterval interface{}, startInterval int) *ScheduleConfig {
	if calendarInterval == nil && startInterval == 0 {
		return nil
	}

	if startInterval > 0 {
		return &ScheduleConfig{Interval: &startInterval}
	}

	extractInt := func(v interface{}) *int {
		if v == nil {
			return nil
		}
		switch n := v.(type) {
		case int:
			return &n
		case int64:
			i := int(n)
			return &i
		case uint64:
			i := int(n)
			return &i
		case float64:
			i := int(n)
			return &i
		}
		return nil
	}

	dictToEntry := func(d map[string]interface{}) CalendarEntry {
		return CalendarEntry{
			Minute:  extractInt(d["Minute"]),
			Hour:    extractInt(d["Hour"]),
			Day:     extractInt(d["Day"]),
			Weekday: extractInt(d["Weekday"]),
			Month:   extractInt(d["Month"]),
		}
	}

	switch v := calendarInterval.(type) {
	case map[string]interface{}:
		return &ScheduleConfig{
			Schedules: []CalendarEntry{dictToEntry(v)},
		}
	case []interface{}:
		entries := make([]CalendarEntry, 0, len(v))
		for _, item := range v {
			if d, ok := item.(map[string]interface{}); ok {
				entries = append(entries, dictToEntry(d))
			}
		}
		if len(entries) > 0 {
			return &ScheduleConfig{Schedules: entries}
		}
	}
	return nil
}

// serviceStatus holds pre-fetched status info from batch launchctl list
type serviceStatus struct {
	status string
	pid    int
}

// classifyPID turns the PID launchd reports for a job into a Status/PID pair.
// It is the single source of truth for the running/loaded boundary, shared by
// the batch (getBatchServiceStatus) and single-service (getServiceStatus)
// paths so the two parsers — which read different launchctl output formats —
// cannot drift back into disagreeing about the same job.
func classifyPID(pid int) (string, int) {
	if pid > 0 {
		return StatusRunning, pid
	}
	return StatusLoaded, 0
}

// getBatchServiceStatus runs `launchctl list` once and returns a map of label -> status/pid
func getBatchServiceStatus() map[string]serviceStatus {
	cmd := exec.Command("launchctl", "list")
	output, err := cmd.Output()
	if err != nil {
		return nil
	}

	result := make(map[string]serviceStatus)
	lines := strings.Split(string(output), "\n")
	for _, line := range lines[1:] { // skip header
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		label := fields[2]
		pid, _ := strconv.Atoi(fields[0])
		status, statusPID := classifyPID(pid)
		result[label] = serviceStatus{status: status, pid: statusPID}
	}
	return result
}

// getServiceStatus classifies a single user service from launchd's report for
// the label alone, matching getBatchServiceStatus: a positive PID means
// running, a loaded job without one is loaded, and a label launchd does not
// know is stopped.
//
// There is deliberately no process-name fallback. Matching `pgrep -f <program>`
// attributed unrelated processes to the job whenever the program was a short
// wrapper command (e.g. `open` matches any command line containing that
// substring), so the detail view reported a fake PID and `running` while the
// batch list path correctly reported `loaded`.
//
// Precondition: label is never empty — getWithStatus is the sole caller and
// classifies an empty Label as StatusUnknown before reaching this path.
func getServiceStatus(label string) (string, int) {
	cmd := exec.Command("launchctl", "list", label)
	output, err := cmd.Output()
	if err != nil {
		// Service is not loaded
		return StatusStopped, 0
	}

	// Extract the PID launchd reports for this job, if any.
	// Format: "PID" = <number>; or similar
	pid := 0
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "\"PID\"") && !strings.HasPrefix(line, "PID") {
			continue
		}
		parts := strings.Split(line, "=")
		if len(parts) < 2 {
			continue
		}
		pidStr := strings.TrimSpace(parts[1])
		pidStr = strings.Trim(pidStr, ";\"")
		if parsed, err := strconv.Atoi(pidStr); err == nil && parsed > 0 {
			pid = parsed
			break
		}
	}

	return classifyPID(pid)
}

// Start loads and starts a service
func (m *UserManager) Start(name string) error {
	if err := validateUserName(name); err != nil {
		return err
	}
	plistPath := filepath.Join(m.getLaunchAgentsPath(), name+".plist")

	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		return fmt.Errorf("service %s not found", name)
	}

	cmd := exec.Command("launchctl", "bootstrap", guiDomain(), plistPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to start service: %s", string(output))
	}

	return nil
}

// Stop stops and unloads a service
func (m *UserManager) Stop(name string) error {
	service, err := m.Get(name)
	if err != nil {
		return err
	}

	target, err := serviceTarget(guiDomain(), service.Label)
	if err != nil {
		// A plist without a Label cannot be loaded by launchd, so there is
		// nothing to stop. (See serviceTarget for why we never issue the
		// malformed launchctl call.)
		return nil
	}

	cmd := exec.Command("launchctl", "bootout", target)
	_, _ = cmd.CombinedOutput() // Ignore error, service may not be loaded

	return nil
}

// Restart stops and starts a service
func (m *UserManager) Restart(name string) error {
	// Try to stop first, ignore errors if not running
	_ = m.Stop(name)

	return m.Start(name)
}

// Create creates a new service with the given config
func (m *UserManager) Create(config *ServiceConfig) error {
	if config.Label == "" {
		return fmt.Errorf("service label is required")
	}
	if err := validateUserName(config.Label); err != nil {
		return err
	}
	if err := validateProgramOrArguments(config); err != nil {
		return err
	}
	if err := validateSocketActivation(config.SocketActivation); err != nil {
		return err
	}

	plistPath := filepath.Join(m.getLaunchAgentsPath(), config.Label+".plist")

	// Check if service already exists
	if _, err := os.Stat(plistPath); err == nil {
		return fmt.Errorf("service %s already exists", config.Label)
	}

	// Ensure LaunchAgents directory exists
	if err := os.MkdirAll(m.getLaunchAgentsPath(), 0755); err != nil {
		return fmt.Errorf("failed to create LaunchAgents directory: %w", err)
	}

	// Ensure log directories exist
	if config.StdoutPath != "" {
		logDir := filepath.Dir(expandTilde(config.StdoutPath))
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return fmt.Errorf("failed to create log directory: %w", err)
		}
	}
	if config.StderrPath != "" {
		logDir := filepath.Dir(expandTilde(config.StderrPath))
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return fmt.Errorf("failed to create log directory: %w", err)
		}
	}

	if err := validateSchedule(config.Schedule); err != nil {
		return err
	}

	return m.writePlist(plistPath, config)
}

// Update updates an existing service
func (m *UserManager) Update(name string, config *ServiceConfig) error {
	if config != nil && strings.EqualFold(config.Label, rotation.AgentLabel) {
		return fmt.Errorf("reserved rotation job label")
	}
	if err := validateUserName(name); err != nil {
		return err
	}
	if err := validateProgramOrArguments(config); err != nil {
		return err
	}
	if err := validateSocketActivation(config.SocketActivation); err != nil {
		return err
	}

	plistPath := filepath.Join(m.getLaunchAgentsPath(), name+".plist")

	// Check if service exists
	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		return fmt.Errorf("service %s not found", name)
	}

	// Stop the service first
	_ = m.Stop(name)

	if err := validateSchedule(config.Schedule); err != nil {
		return err
	}

	// Preserve keys LaunchPal does not model: read the existing plist and
	// merge so unmodeled keys (ProcessType, Nice, …) survive while modeled
	// keys stay form-authoritative. If the existing plist cannot be read or
	// parsed (e.g. corrupt file), degrade to a fresh write rather than
	// failing the Update.
	modeled := BuildPlistDict(config, true)
	if existing, err := readPlistMap(plistPath); err == nil {
		modeled = mergeUnmodeledKeys(modeled, existing)
	}

	if err := m.writePlistDict(plistPath, modeled); err != nil {
		return err
	}

	return nil
}

// validateProgramOrArguments enforces the launchd invariant that a service
// plist MUST specify either Program or at least one entry in ProgramArguments.
// Both empty would write a plist that launchd refuses to load. This is the
// single source of truth shared by UserManager and SystemManager so any path
// that bypasses the frontend still trips the same guard.
//
// A nil config is treated as a configuration error so callers can rely on the
// validator as a single chokepoint (UserManager and SystemManager had
// inconsistent nil handling before this helper existed). A non-empty
// Arguments slice with whitespace-only entries (e.g. []string{"   "}) is
// intentionally allowed: parseShellArgs already collapses pure whitespace
// input to an empty slice, and a legitimate caller may want to pass a single
// blank string as argv[0] for testing.
func validateProgramOrArguments(config *ServiceConfig) error {
	if config == nil {
		return fmt.Errorf("service config is required")
	}
	if config.Program == "" && len(config.Arguments) == 0 {
		return fmt.Errorf("service must specify either Program or at least one argument in Arguments")
	}
	return nil
}

func validateUserName(name string) error {
	if strings.EqualFold(name, rotation.AgentLabel) {
		return fmt.Errorf("manage the rotation job in Settings")
	}
	return validateRoutingName(name)
}

// validateRoutingName rejects any service routing name (or CreateService's
// config.Label) that is not a single path component, so it cannot escape the
// manager's base directory when joined into a plist path. filepath.Join alone
// does not confine a "../.." value. A name containing a path separator or a NUL
// byte, or equal to "." or "..", is rejected; any other single component passes
// — including a reverse-DNS label that merely contains consecutive dots (e.g.
// "com.example..worker"), which is a legal launchd label and, having no
// separator, cannot traverse out of the base directory. (Rejecting the ".."
// substring outright would wrongly make such an on-disk service unmanageable
// while list() still surfaces it.) This is the single source of truth shared by
// the user, system, and read-only managers — a GUI-side defense in depth (the
// privileged helper independently re-validates system-domain writes, but the
// managers must not rely on that alone).
func validateRoutingName(name string) error {
	if name == "" {
		return fmt.Errorf("service name is required")
	}
	if strings.ContainsAny(name, "/\x00") {
		return fmt.Errorf("service name %q must not contain a path separator or NUL byte", name)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("service name %q must be a single path component", name)
	}
	return nil
}

// validateSchedule checks that a ScheduleConfig has valid values
func validateSchedule(s *ScheduleConfig) error {
	if s == nil {
		return nil
	}
	if s.Interval != nil && *s.Interval < 10 {
		return fmt.Errorf("StartInterval must be at least 10 seconds, got %d", *s.Interval)
	}
	for i, e := range s.Schedules {
		if err := validateCalendarEntry(i, e); err != nil {
			return err
		}
	}
	return nil
}

// validateCalendarEntry checks that a CalendarEntry has valid field ranges
func validateCalendarEntry(index int, e CalendarEntry) error {
	checks := []struct {
		field string
		val   *int
		min   int
		max   int
	}{
		{"Minute", e.Minute, 0, 59},
		{"Hour", e.Hour, 0, 23},
		{"Day", e.Day, 1, 31},
		{"Weekday", e.Weekday, 0, 6},
		{"Month", e.Month, 1, 12},
	}
	for _, c := range checks {
		if c.val != nil && (*c.val < c.min || *c.val > c.max) {
			return fmt.Errorf("schedule entry %d: %s must be %d-%d, got %d", index, c.field, c.min, c.max, *c.val)
		}
	}
	return nil
}

// Delete removes a service
func (m *UserManager) Delete(name string) error {
	if err := validateUserName(name); err != nil {
		return err
	}
	plistPath := filepath.Join(m.getLaunchAgentsPath(), name+".plist")

	// Check if service exists
	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		return fmt.Errorf("service %s not found", name)
	}

	// Stop the service first
	_ = m.Stop(name)

	// Remove the plist file
	if err := os.Remove(plistPath); err != nil {
		return fmt.Errorf("failed to delete service: %w", err)
	}

	return nil
}

// GetPlist returns the raw plist content
func (m *UserManager) GetPlist(name string) (string, error) {
	if err := validateUserName(name); err != nil {
		return "", err
	}
	plistPath := filepath.Join(m.getLaunchAgentsPath(), name+".plist")

	data, err := os.ReadFile(plistPath)
	if err != nil {
		return "", fmt.Errorf("failed to read plist file: %w", err)
	}

	return string(data), nil
}

// GetPlistContent returns the current plist content normalized to XML. Binary
// plists are converted via plutil. If the plist file does not exist an empty
// Content is returned with no error so callers (e.g. the diff preview) can
// represent the service as having no current version.
func (m *UserManager) GetPlistContent(name string) (*plistutil.Content, error) {
	if err := validateUserName(name); err != nil {
		return nil, err
	}
	plistPath := filepath.Join(m.getLaunchAgentsPath(), name+".plist")

	content, err := plistutil.NormalizeFromPath(plistPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &plistutil.Content{}, nil
		}
		return nil, fmt.Errorf("failed to read plist file: %w", err)
	}
	return content, nil
}

// GetLogs returns stdout or stderr log content classified as a LogsResult.
func (m *UserManager) GetLogs(name string, logType string) (LogsResult, error) {
	return getServiceLogs(m.Get, name, logType, true)
}

// ClearLogs truncates the configured stdout or stderr log file for the
// service to 0 bytes. The file's inode, owner, and mode are preserved; the
// file is not deleted. Errno mapping comes from the OpenFile call itself
// rather than a separate Lstat — the kernel's answer is the only one
// without a TOCTOU window.
func (m *UserManager) ClearLogs(name string, logType string) error {
	logPath, err := validateClearLogsArgs(m.Get, name, logType, true)
	if err != nil {
		return err
	}
	return truncateLogFile(logPath)
}

// GetLogClearStatus returns the resolved log path, its existence, and
// whether the current process can write it without following symlinks.
// Errors are only returned for missing services; other states are encoded
// in the returned LogClearStatus.
func (m *UserManager) GetLogClearStatus(name string, logType string) (LogClearStatus, error) {
	service, err := m.Get(name)
	if err != nil {
		return LogClearStatus{}, err
	}
	logPath := selectLogPath(service, logType)
	if logPath == "" {
		return LogClearStatus{}, nil
	}
	return logClearStatusFor(expandTilde(logPath)), nil
}

// expandTilde expands ~ to the user's home directory
func expandTilde(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			home = os.Getenv("HOME")
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

// writePlist writes a new ServiceConfig to a plist file. For a cloned service
// it also carries over the source's socket details the form does not show.
func (m *UserManager) writePlist(path string, config *ServiceConfig) error {
	pd := BuildPlistDict(config, true)
	source := config.SocketActivation.CloneFrom
	if source != "" && config.SocketActivation.Status == SocketEnabled {
		if err := validateUserName(source); err != nil {
			return err
		}
		existing, err := readPlistMap(filepath.Join(m.getLaunchAgentsPath(), source+".plist"))
		if err != nil {
			return fmt.Errorf("failed to copy socket settings from %s: %w", source, err)
		}
		original := parseSocketActivation(existing[socketsKey], existing[inetdKey])
		if original.Status != SocketEnabled {
			return fmt.Errorf("the socket settings of %s changed and can no longer be copied; reopen the copy form", source)
		}
		if sameSocketPort(original.Port, config.SocketActivation.Port) {
			return fmt.Errorf("port %s is used by %s; choose a different port", config.SocketActivation.Port, source)
		}
		inheritSocketDetails(pd, existing)
	}
	return m.writePlistDict(path, pd)
}

// writePlistDict encodes pd as an indented XML plist (via the shared
// encodeDict so user and system domains never diverge in the bytes they
// write) and writes it to path with mode 0644. Split out from writePlist so
// Update can pass a dict already merged with the existing plist's unmodeled
// keys, while Create keeps passing a freshly built dict.
func (m *UserManager) writePlistDict(path string, pd map[string]any) error {
	data, err := encodeDict(pd)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write plist file: %w", err)
	}
	return nil
}

// Kickstart immediately runs a user service using launchctl kickstart -k.
// If the service is not loaded, it bootstraps it first.
func (m *UserManager) Kickstart(name string) error {
	if err := validateUserName(name); err != nil {
		return err
	}
	plistPath := filepath.Join(m.getLaunchAgentsPath(), name+".plist")

	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		return fmt.Errorf("service %s not found", name)
	}

	// Read plist to get the label
	data, err := os.ReadFile(plistPath)
	if err != nil {
		return fmt.Errorf("failed to read plist file: %w", err)
	}

	var pd plistData
	if _, err := plist.Unmarshal(data, &pd); err != nil {
		return fmt.Errorf("failed to parse plist: %w", err)
	}

	domain := guiDomain()
	target, err := serviceTarget(domain, pd.Label)
	if err != nil {
		return fmt.Errorf("cannot kickstart %s: %w", name, err)
	}

	// Check if the service is loaded by querying launchctl list
	checkCmd := exec.Command("launchctl", "list", pd.Label)
	if err := checkCmd.Run(); err != nil {
		// Service is not loaded — bootstrap it first
		bootstrapCmd := exec.Command("launchctl", "bootstrap", domain, plistPath)
		if output, err := bootstrapCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("failed to bootstrap service: %s", string(output))
		}
	}

	// Kickstart with -k to terminate existing process and restart
	kickCmd := exec.Command("launchctl", "kickstart", "-k", target)
	if output, err := kickCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to kickstart service: %s", string(output))
	}

	return nil
}

// Ensure UserManager implements Manager interface
var _ Manager = (*UserManager)(nil)
