import { flushPromises, shallowMount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import ServiceDetail from '../[name].vue'
import type { Service } from '~/types/wails'

const name = 'com.example.worker'
const service = {
  name,
  label: name,
  type: 'user',
  program: '/usr/bin/true',
  abandonProcessGroup: true,
  environment: { FIRST: 'example-a', SECOND: 'example-b' },
}

async function mountDetail(status = 'running', overrides: Partial<Service> = {}, rotationEnabled = false) {
  const kickstart = vi.fn()
  const updateService = vi.fn().mockResolvedValue(undefined)
  const getService = vi.fn().mockResolvedValue({ ...service, status, ...overrides })
  const GetUserRotationStatus = vi.fn().mockResolvedValue({ enabled: rotationEnabled, state: 'Failed', error: 'Job unloaded' })
  vi.stubGlobal('useRoute', () => ({ params: { name }, query: {} }))
  vi.stubGlobal('go', { main: { App: { GetUserRotationStatus, GetService: getService, KickstartService: kickstart, UpdateService: updateService } } })
  const wrapper = shallowMount(ServiceDetail, {
    global: {
      stubs: { teleport: true, NuxtLink: true, StatusConfidenceIcon: true, RotationPreference: false, ServiceSummary: true, ServiceLogs: true, CreateServiceModal: { name: 'CreateServiceModal', props: ['prefill'], template: '<div />' }, ScheduleForm: false, SocketActivationForm: false },
    },
  })
  await flushPromises()
  return { wrapper, kickstart, getService, updateService }
}

afterEach(() => vi.unstubAllGlobals())

it.each([true, false])('submits Abandon Process Group as %s from the edit form', async (enabled) => {
  const { wrapper, updateService } = await mountDetail()
  try {
    await wrapper.findAll('button').find(button => button.text() === 'Edit')!.trigger('click')
    const checkbox = wrapper.get<HTMLInputElement>('input[aria-describedby]')
    expect(checkbox.element.checked).toBe(true)
    await checkbox.setValue(enabled)
    await wrapper.findAll('button').find(button => button.text() === 'Save Changes')!.trigger('click')
    expect(updateService).toHaveBeenCalledExactlyOnceWith(name, expect.objectContaining({ abandonProcessGroup: enabled }))
    await flushPromises()
  } finally {
    wrapper.unmount()
  }
})

it('masks each existing environment value until that row is revealed', async () => {
  const { wrapper } = await mountDetail()
  try {
    await wrapper.findAll('button').find(button => button.text() === 'Edit')!.trigger('click')
    expect(wrapper.findAll('input[placeholder="Value"]').map(input => input.attributes('type'))).toEqual(['password', 'password'])
    await wrapper.get('button[title="Show value"]').trigger('click')
    expect(wrapper.findAll('input[placeholder="Value"]').map(input => input.attributes('type'))).toEqual(['text', 'password'])
  } finally {
    wrapper.unmount()
  }
})

it('does not kickstart a running service when Run Now is cancelled', async () => {
  const { wrapper, kickstart } = await mountDetail()
  try {
    await wrapper.findAll('button').find(button => button.text() === 'Run Now')!.trigger('click')
    expect(wrapper.text()).toContain('Kickstart will terminate the existing process')
    expect(kickstart).not.toHaveBeenCalled()
    await wrapper.findAll('button').find(button => button.text() === 'Cancel')!.trigger('click')
    expect(wrapper.text()).not.toContain('Kickstart will terminate the existing process')
    expect(kickstart).not.toHaveBeenCalled()
  } finally {
    wrapper.unmount()
  }
})

it.each(['running', 'loaded'])('runs and refreshes a %s service', async (status) => {
  const { wrapper, kickstart, getService } = await mountDetail(status)
  try {
    await wrapper.findAll('button').find(button => button.text() === 'Run Now')!.trigger('click')
    if (status === 'running') {
      expect(kickstart).not.toHaveBeenCalled()
      await wrapper.findAll('button').filter(button => button.text() === 'Run Now').at(-1)!.trigger('click')
    } else {
      expect(wrapper.text()).not.toContain('Kickstart will terminate the existing process')
    }
    await flushPromises()
    expect(kickstart).toHaveBeenCalledExactlyOnceWith(name)
    expect(getService).toHaveBeenCalledTimes(2)
  } finally {
    wrapper.unmount()
  }
})

it.each([
  { status: 'enabled', port: '2222', address: '127.0.0.1' },
  { status: 'unsupported' },
] as const)('submits unchanged socket settings ($status) on an unrelated save', async (socketActivation) => {
  const { wrapper, updateService } = await mountDetail('loaded', { socketActivation })
  try {
    await wrapper.findAll('button').find(button => button.text() === 'Edit')!.trigger('click')
    expect(wrapper.find('[data-testid="socket-unsupported"]').exists()).toBe(socketActivation.status === 'unsupported')
    await wrapper.findAll('button').find(button => button.text() === 'Save Changes')!.trigger('click')
    expect(updateService).toHaveBeenCalledExactlyOnceWith(name, expect.objectContaining({ socketActivation }))
    await flushPromises()
  } finally {
    wrapper.unmount()
  }
})

it('blocks saving without a port and shows a backend rejection verbatim', async () => {
  const { wrapper, updateService } = await mountDetail('loaded', { socketActivation: { status: 'enabled', port: '2222' } })
  updateService.mockRejectedValue('unknown TCP service name "nope"')
  try {
    await wrapper.findAll('button').find(button => button.text() === 'Edit')!.trigger('click')
    const save = wrapper.findAll('button').find(button => button.text() === 'Save Changes')!
    await wrapper.get('[data-testid="socket-port"]').setValue('')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="socket-port"]').setValue('nope')
    await save.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('unknown TCP service name "nope"')
  } finally {
    wrapper.unmount()
  }
})

it.each([
  { before: 'disabled', stdoutPath: undefined },
  { before: 'enabled', stdoutPath: '/tmp/example.log' },
] as const)('drops the stdout path only when socket activation is newly enabled (was $before)', async ({ before, stdoutPath }) => {
  const { wrapper, updateService } = await mountDetail('loaded', {
    stdoutPath: '/tmp/example.log', stderrPath: '/tmp/example.err', socketActivation: { status: before, port: '2222' },
  })
  try {
    await wrapper.findAll('button').find(button => button.text() === 'Edit')!.trigger('click')
    await wrapper.get('[data-testid="socket-enabled"]').setValue(true)
    await wrapper.findAll('button').find(button => button.text() === 'Save Changes')!.trigger('click')
    expect(updateService.mock.calls[0]![1]).toMatchObject({ stderrPath: '/tmp/example.err' })
    expect(updateService.mock.calls[0]![1].stdoutPath).toBe(stdoutPath)
    await flushPromises()
  } finally {
    wrapper.unmount()
  }
})

it.each([true, false])('preserves preference %s on edit and copy despite failed rotation', async (enabled) => {
  const { wrapper, updateService } = await mountDetail('loaded', { stderrPath: '/example.log' }, enabled)
  try {
    await wrapper.get('button[title="Copy this service"]').trigger('click')
    expect(wrapper.getComponent({ name: 'CreateServiceModal' }).props('prefill')).toMatchObject({ rotateLogs: enabled })
    await wrapper.findAll('button').find(button => button.text() === 'Edit')!.trigger('click')
    expect(wrapper.get<HTMLInputElement>('[data-testid="rotate-logs"]').element.checked).toBe(enabled)
    expect(wrapper.text()).toContain('Rotation failed: Job unloaded')
    await wrapper.findAll('button').find(button => button.text() === 'Save Changes')!.trigger('click')
    expect(updateService).toHaveBeenCalledWith(name, expect.objectContaining({ rotateLogs: enabled }))
    await flushPromises()
  } finally {
    wrapper.unmount()
  }
})
