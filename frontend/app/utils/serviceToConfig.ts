import type { Service, ServiceConfig } from '~/types/wails'
import { cloneKeepAlive } from '~/utils/launchPolicy'
import { disabledSocketActivation } from '~/utils/socketActivation'

// stdoutPath / stderrPath are intentionally omitted: CreateServiceModal always
// re-derives log paths from `composeLogPaths(serviceType, settings, label)` at
// submit time, so passing the source service's log paths would be discarded
// and misleading. keepAlive is deep-copied so the clone form can edit it
// without mutating the source service object. cloneFrom lets the backend carry
// over the socket details the form does not show.
export function serviceToConfig(svc: Service): ServiceConfig {
  return {
    label: svc.label,
    program: svc.program,
    arguments: svc.arguments ? [...svc.arguments] : [],
    runAtLoad: svc.runAtLoad,
    keepAlive: cloneKeepAlive(svc.keepAlive),
    throttleInterval: svc.throttleInterval,
    wakeSystem: svc.wakeSystem,
    abandonProcessGroup: svc.abandonProcessGroup,
    socketActivation: { ...(svc.socketActivation ?? disabledSocketActivation()), cloneFrom: svc.name },
    schedule: svc.schedule ? { ...svc.schedule } : undefined,
    environment: svc.environment ? { ...svc.environment } : undefined,
    workingDirectory: svc.workingDirectory,
  }
}
