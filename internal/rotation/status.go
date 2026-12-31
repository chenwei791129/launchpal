package rotation

import "time"

type Status struct {
	Enabled      bool   `json:"enabled"` // Saved preference, not job health or path authorization.
	Shared       bool   `json:"shared"`
	State        string `json:"state"`
	LastCheck    string `json:"lastCheck"`
	LastRotation string `json:"lastRotation"`
	Error        string `json:"error"`
}

func (s Status) failed(reason string) Status {
	s.State, s.Error = "Failed", reason
	return s
}

func (u *User) Status(name, stream string) Status {
	s := Status{State: "Disabled"}
	c, err := u.rules()
	if err != nil {
		return s.failed(err.Error())
	}
	r, ok := c.Rules[name]
	s.Enabled = ok
	h, err := u.history()
	if err != nil {
		return s.failed(err.Error())
	}
	if reason := h.Setup[name]; reason != "" {
		return s.failed(reason)
	}
	if len(c.Rules) == 0 {
		return s
	}
	current, err := u.current(name)
	if err != nil {
		if !ok {
			return s
		}
		return s.failed(err.Error())
	}
	if ok && current != r {
		return s.failed("Service changed. Save the rotation preference again.")
	}
	p := current.Stdout
	if stream == "stderr" {
		p = current.Stderr
	}
	if p != "" {
		for other, ref := range c.Rules {
			if other == name {
				continue
			}
			if (ref.Stdout == p || ref.Stderr == p) && u.matches(other, ref) == nil {
				s.Shared = true
				break
			}
		}
	}
	if !ok && !s.Shared {
		return s
	}
	if h.JobError != "" {
		return s.failed(h.JobError)
	}
	exists, err := u.hasAgent()
	if err != nil {
		return s.failed(err.Error())
	}
	loaded, err := u.loaded()
	if err != nil {
		return s.failed(err.Error())
	}
	if !exists || !loaded {
		return s.failed("Rotation job is missing or unloaded. Sync it in Settings.")
	}
	if p == "" {
		return s
	}
	record := h.Checks[p]
	s.LastCheck = record.LastCheck
	s.LastRotation = record.LastRotation
	s.Error = record.Error
	when, _ := time.Parse(time.RFC3339, record.LastCheck)
	switch {
	case s.Error != "":
		s.State = "Failed"
	case time.Since(when) > 2*time.Hour:
		s.State = "Pending"
	default:
		s.State = "Healthy"
	}
	return s
}
