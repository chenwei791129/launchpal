import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import CreateServiceModal from '../CreateServiceModal.vue'
import type { ServiceConfig, SocketActivation } from '~/types/wails'
import { emptyKeepAlive } from '~/utils/launchPolicy'

const createService = vi.fn()
let wrapper: VueWrapper

beforeEach(() => {
  createService.mockReset().mockResolvedValue(undefined)
  vi.stubGlobal('go', { main: { App: {
    CreateService: createService,
    GetSettings: vi.fn().mockResolvedValue({ userLogDir: '~/Library/Logs', systemLogDir: '/Library/Logs' }),
  } } })
})

afterEach(() => {
  wrapper.unmount()
  vi.unstubAllGlobals()
})

async function open(socketActivation?: SocketActivation) {
  const prefill: ServiceConfig | null = socketActivation
    ? {
        label: 'com.example.source',
        program: '/usr/bin/true',
        runAtLoad: false,
        keepAlive: emptyKeepAlive(),
        wakeSystem: false,
        abandonProcessGroup: false,
        socketActivation,
      }
    : null
  wrapper = mount(CreateServiceModal, { props: { isOpen: true, prefill } })
  await flushPromises()
  await wrapper.get('input[placeholder="com.example.myservice"]').setValue('com.example.new')
  await wrapper.get('input[placeholder="/usr/local/bin/myapp"]').setValue('/bin/cat')
}

const submit = () => wrapper.findAll('button').find(b => b.text() === 'Create Service')!
const port = () => wrapper.get<HTMLInputElement>('[data-testid="socket-port"]')
const policy = (name: string) => wrapper.get<HTMLInputElement>(`[data-testid="launch-policy-${name}"]`)

describe('socket activation in the create form', () => {
  it('is off by default, and selects On Demand once enabled', async () => {
    await open()
    expect(wrapper.find('[data-testid="socket-port"]').exists()).toBe(false)
    await wrapper.get('[data-testid="socket-enabled"]').setValue(true)
    expect(policy('onDemand').element.checked).toBe(true)
    expect(wrapper.find('[data-testid="socket-policy-hint"]').exists()).toBe(false)
    for (const invalid of ['', '0', '65536']) {
      await port().setValue(invalid)
      expect(submit().attributes('disabled')).toBeDefined()
    }
    await port().setValue(' 2222 ')
    await submit().trigger('click')
    expect(createService).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      runAtLoad: false,
      socketActivation: { status: 'enabled', port: '2222' },
      stdoutPath: undefined,
      stderrPath: '~/Library/Logs/com.example.new/stderr.log',
    }))
  })

  it('restores the previous launch policy when socket activation is disabled', async () => {
    await open()
    await policy('keepAlive').setValue()
    const socketToggle = wrapper.get('[data-testid="socket-enabled"]')
    await socketToggle.setValue(true)
    await socketToggle.setValue(false)
    expect(policy('keepAlive').element.checked).toBe(true)
  })

  it('requires a clone to use a different port and keeps the rest', async () => {
    await open({ status: 'enabled', port: '2222', address: '127.0.0.1', cloneFrom: 'com.example.source' })
    expect(port().element.value).toBe('')
    await port().setValue('2222')
    expect(wrapper.get('[data-testid="socket-port-error"]').text()).toContain('used by the service you are copying')
    expect(submit().attributes('disabled')).toBeDefined()
    await port().setValue('2223')
    await submit().trigger('click')
    expect(createService).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      socketActivation: { status: 'enabled', port: '2223', address: '127.0.0.1', cloneFrom: 'com.example.source' },
    }))
  })

  it('warns when the source socket settings cannot be copied', async () => {
    await open({ status: 'unsupported', cloneFrom: 'com.example.source' })
    expect(wrapper.find('[data-testid="socket-clone-warning"]').exists()).toBe(true)
    await submit().trigger('click')
    expect(createService).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ socketActivation: { status: 'disabled' } }))
  })
})
