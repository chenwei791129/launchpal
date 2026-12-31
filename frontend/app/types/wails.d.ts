// KeepAliveConfig mirrors launchd's KeepAlive key, which may be a plain boolean
// or a dictionary of conditions. `mode` records the original plist form so it
// round-trips without loss. The optional boolean sub-keys are absent when unset
// (distinguishing "not configured" from explicit true/false); the map sub-keys
// carry PathState / OtherJobEnabled entries verbatim even though the UI does not
// edit them.
export interface KeepAliveConfig {
  enabled: boolean
  mode: '' | 'boolean' | 'dictionary'
  successfulExit?: boolean
  crashed?: boolean
  afterInitialDemand?: boolean
  networkState?: boolean
  pathState?: Record<string, boolean>
  otherJobEnabled?: Record<string, boolean>
}

// SocketActivation covers one TCP listener with one process per connection.
// `unsupported` marks Sockets / inetdCompatibility content the form cannot
// represent; the backend keeps it verbatim on update.
export interface SocketActivation {
  status: 'disabled' | 'enabled' | 'unsupported'
  port?: string
  address?: string
  cloneFrom?: string
}

export interface Service {
  abandonProcessGroup: boolean
  socketActivation: SocketActivation
  name: string
  label: string
  status: 'running' | 'stopped' | 'unknown' | 'loaded'
  pid?: number
  path: string
  program?: string
  arguments?: string[]
  runAtLoad: boolean
  keepAlive: KeepAliveConfig
  throttleInterval?: number
  wakeSystem: boolean
  schedule?: ScheduleConfig
  environment?: Record<string, string>
  stdoutPath?: string
  stderrPath?: string
  workingDirectory?: string
  type: 'user' | 'system' | 'apple-system'
  readOnly: boolean
  plistFormat: 'xml' | 'binary' | 'unknown'
  statusConfidence: 'verified' | 'unverified'
}

export interface CalendarEntry {
  minute?: number
  hour?: number
  day?: number
  weekday?: number
  month?: number
}

export interface ScheduleConfig {
  schedules?: CalendarEntry[]
  interval?: number
}

export interface PlistContent {
  data: string
  format: 'xml' | 'binary' | 'unknown' | ''
  convertFailed: boolean
}

export interface LogClearStatus {
  logPath: string
  exists: boolean
  userWritable: boolean
  // Byte count from Stat() on the same descriptor the writability probe
  // opened; 0 whenever no descriptor was obtained (empty path, missing file,
  // unopenable file) as well as for a genuinely empty file. Pair with
  // `exists` to tell those apart.
  size: number
}

export interface LogsResult {
  content: string
  status: 'ok' | 'no-path' | 'not-found'
  path: string
}

export interface Backup {
  id: string
  service: string
  timestamp: string
  path: string
  originalPath?: string
}

export interface RotationStatus {
  state: 'Healthy' | 'Pending' | 'Failed' | 'Disabled'
  enabled: boolean
  shared: boolean
  lastCheck: string
  lastRotation: string
  error: string
}

export interface RotationInstallation {
  count: number
  pending: boolean
  error: string
}

export interface ServiceConfig {
  rotateLogs?: boolean
  abandonProcessGroup: boolean
  socketActivation: SocketActivation
  label: string
  program?: string
  arguments?: string[]
  runAtLoad: boolean
  keepAlive: KeepAliveConfig
  throttleInterval?: number
  wakeSystem: boolean
  schedule?: ScheduleConfig
  environment?: Record<string, string>
  stdoutPath?: string
  stderrPath?: string
  workingDirectory?: string
}

export type AdminModeState = 'disabled' | 'requesting' | 'enabled' | 'shutting_down'

export interface AdminModeStatus {
  state: AdminModeState
  error: string | null
}

export interface Settings {
  userLogDir: string
  systemLogDir: string
}

export interface DeleteServiceOptions {
  deleteLogs: boolean
}

declare global {
  interface Window {
    go: {
      main: {
        App: {
          ListServices(): Promise<Service[]>
          GetUserRotationStatus(name: string, stream: string): Promise<RotationStatus>
          GetUserRotationInstallation(): Promise<RotationInstallation>
          SyncUserRotation(): Promise<void>
          UninstallUserRotation(): Promise<void>
          GetService(name: string): Promise<Service>
          StartService(name: string): Promise<void>
          StopService(name: string): Promise<void>
          RestartService(name: string): Promise<void>
          KickstartService(name: string): Promise<void>
          GetPlist(name: string): Promise<string>
          GetLogs(name: string, logType: string): Promise<LogsResult>
          ClearLogs(name: string, logType: string): Promise<void>
          ClearSystemLogs(name: string, serviceType: string, logType: string): Promise<void>
          GetLogClearStatus(name: string, serviceType: string, logType: string): Promise<LogClearStatus>
          CreateService(config: ServiceConfig): Promise<string>
          UpdateService(name: string, config: ServiceConfig): Promise<string>
          DeleteService(name: string): Promise<string>
          ListSystemServices(): Promise<Service[]>
          ListAppleSystemServices(): Promise<Service[]>
          GetSystemService(name: string, serviceType: string): Promise<Service>
          GetSystemPlist(name: string, serviceType: string): Promise<string>
          GetSystemLogs(name: string, serviceType: string, logType: string): Promise<LogsResult>
          ListAllBackups(): Promise<Backup[]>
          ListBackups(serviceName: string): Promise<Backup[]>
          GetBackupContent(serviceName: string, backupID: string): Promise<PlistContent>
          GetCurrentPlist(name: string): Promise<PlistContent>
          GetCurrentSystemPlist(name: string): Promise<PlistContent>
          RestoreBackup(serviceName: string, backupID: string): Promise<string>
          GetVersion(): Promise<string>
          CheckPermissions(): Promise<Record<string, boolean>>
          EnableAdminMode(): Promise<void>
          DisableAdminMode(): Promise<void>
          GetAdminModeStatus(): Promise<AdminModeStatus>
          StartSystemService(name: string): Promise<void>
          StopSystemService(name: string): Promise<void>
          RestartSystemService(name: string): Promise<void>
          CreateSystemService(config: ServiceConfig): Promise<void>
          UpdateSystemService(name: string, config: ServiceConfig): Promise<void>
          DeleteSystemService(name: string, options: DeleteServiceOptions): Promise<string>
          GetSettings(): Promise<Settings>
          UpdateSettings(s: Settings): Promise<void>
        }
      }
    }
  }
}

export {}
