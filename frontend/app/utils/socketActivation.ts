import type { SocketActivation } from '~/types/wails'

export function disabledSocketActivation(): SocketActivation {
  return { status: 'disabled' }
}

// socketPortError returns why the port cannot be submitted, or '' when it can.
// Service names and the listen address are checked by the backend, which can
// look them up. `sourcePort` is the port a cloned service must not reuse.
export function socketPortError(sa: SocketActivation, sourcePort?: string): string {
  if (sa.status !== 'enabled') return ''
  const { port } = sa
  if (!port) return 'Port or service name is required.'
  if (/^\d+$/.test(port)) {
    const portNumber = Number(port)
    if (portNumber < 1 || portNumber > 65535) return 'Port must be between 1 and 65535.'
  }
  if (port === sourcePort) {
    return `Port ${port} is used by the service you are copying. Choose a different port.`
  }
  return ''
}

export function describeSocketActivation(sa: SocketActivation | undefined): string {
  if (sa?.status === 'enabled') return `Port ${sa.port} on ${sa.address || 'all interfaces'}`
  if (sa?.status === 'unsupported') return 'Custom (see the Inspect tab)'
  return 'No'
}
