import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import CreateServiceModal from '../CreateServiceModal.vue'
import RotationSettings from '../RotationSettings.vue'
import ServiceLogs from '../ServiceLogs.vue'
import { rotationWarning } from '~/composables/rotationWarning'
import type { ServiceConfig } from '~/types/wails'

afterEach(() => {
  vi.unstubAllGlobals()
  rotationWarning.value = ''
})

it.each([undefined, true, false])('defaults on and preserves a clone preference of %s', async (preference) => {
  const CreateService = vi.fn().mockResolvedValue('Service saved; setup failed')
  vi.stubGlobal('go', { main: { App: { CreateService } } })
  const prefill = preference === undefined ? null : {
    label: 'source', program: '/bin/true', rotateLogs: preference,
    socketActivation: { status: 'disabled' }, keepAlive: { enabled: false, mode: '' },
  } as ServiceConfig
  const wrapper = mount(CreateServiceModal, { props: { isOpen: true, prefill } })
  const box = wrapper.get<HTMLInputElement>('[data-testid="rotate-logs"]')
  expect(box.element.disabled).toBe(true)
  expect(box.element.checked).toBe(false)
  await wrapper.get('input[placeholder="com.example.myservice"]').setValue('example')
  expect(box.element.checked).toBe(preference ?? true)
  expect(wrapper.text()).toContain('Concurrent writes can be lost')
  if (prefill) {
    await wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))!.trigger('click')
    await flushPromises()
    expect(CreateService).toHaveBeenCalledWith(expect.objectContaining({ rotateLogs: preference }))
    expect(rotationWarning.value).toContain('setup failed')
    expect(wrapper.emitted('created')).toBeTruthy()
  }
  wrapper.unmount()
})

it.each(['user', 'system', 'apple-system'])('only queries user rotation in Logs (%s)', async (serviceType) => {
  const GetUserRotationStatus = vi.fn().mockResolvedValue({
    state: 'Failed', enabled: false, shared: true, lastCheck: 'today', lastRotation: 'yesterday', error: 'Permission denied',
  })
  vi.stubGlobal('go', { main: { App: { GetUserRotationStatus } } })
  const wrapper = mount(ServiceLogs, { props: { serviceType, serviceName: 'example' } })
  await flushPromises()
  if (serviceType === 'user') {
    expect(GetUserRotationStatus).toHaveBeenCalledWith('example', 'stdout')
    expect(wrapper.text()).toContain('Rotation: Failed')
    expect(wrapper.text()).toContain('Service preference: Off')
    expect(wrapper.text()).toContain('Last rotation: yesterday')
    expect(wrapper.text()).toContain('Permission denied')
    expect(wrapper.text()).toContain('all writers')
  } else {
    expect(GetUserRotationStatus).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('Rotation:')
  }
  wrapper.unmount()
})

it('requires explicit uninstall confirmation and refreshes Settings', async () => {
  const GetUserRotationInstallation = vi.fn().mockResolvedValueOnce({ count: 1, pending: true }).mockResolvedValue({ count: 0 })
  const UninstallUserRotation = vi.fn()
  vi.stubGlobal('go', { main: { App: { GetUserRotationInstallation, UninstallUserRotation } } })
  const wrapper = mount(RotationSettings)
  await flushPromises()
  expect(wrapper.text()).toContain('Update pending')
  await wrapper.findAll('button').find(b => b.text() === 'Uninstall')!.trigger('click')
  expect(UninstallUserRotation).not.toHaveBeenCalled()
  await wrapper.findAll('button').find(b => b.text() === 'Confirm uninstall')!.trigger('click')
  await flushPromises()
  expect(UninstallUserRotation).toHaveBeenCalledOnce()
  expect(wrapper.text()).toContain('Configured services: 0')
  wrapper.unmount()
})
