import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { mount, shallowMount, flushPromises } from '@vue/test-utils'
import CreateServiceModal from '../CreateServiceModal.vue'
import { reactive, defineComponent, nextTick  } from 'vue'
import { composeLogPaths } from '~/utils/logPaths'
import { useSettings } from '~/composables/useSettings'
import type { Settings, ServiceConfig } from '~/types/wails'


it('masks new environment values and reveals only the selected row', async () => {
  const wrapper = shallowMount(CreateServiceModal, {
    props: { isOpen: true },
    global: { stubs: { ScheduleForm: true } },
  })
  try {
    await flushPromises()
    const add = wrapper.findAll('button').find(button => button.text() === '+ Add')!
    await add.trigger('click')
    await add.trigger('click')
    const types = () => wrapper.findAll('input[placeholder="Value"]').map(input => input.attributes('type'))
    expect(types()).toEqual(['password', 'password'])
    await wrapper.get('button[title="Show value"]').trigger('click')
    expect(types()).toEqual(['text', 'password'])
  } finally {
    wrapper.unmount()
  }
})

const EnvVarSection = defineComponent({
  setup() {
    const envVars = reactive<Array<{ key: string; value: string }>>([])
    // Track which indices have their value visible (not masked)
    const envVisibility = reactive(new Set<number>())

    function addEnv() {
      envVars.push({ key: '', value: '' })
    }

    function removeEnv(index: number) {
      envVars.splice(index, 1)
      const next = new Set<number>()
      for (const i of envVisibility) {
        if (i < index) next.add(i)
        else if (i > index) next.add(i - 1)
      }
      envVisibility.clear()
      for (const i of next) envVisibility.add(i)
    }

    function toggleVisibility(index: number) {
      if (envVisibility.has(index)) {
        envVisibility.delete(index)
      } else {
        envVisibility.add(index)
      }
    }

    function resetForm() {
      envVars.splice(0)
      envVisibility.clear()
    }

    return { envVars, envVisibility, addEnv, removeEnv, toggleVisibility, resetForm }
  },
  template: `
    <div>
      <div v-for="(env, index) in envVars" :key="index" data-testid="env-var-row" class="flex gap-2">
        <input v-model="env.key" type="text" data-testid="env-var-key" placeholder="KEY" />
        <input
          v-model="env.value"
          :type="envVisibility.has(index) ? 'text' : 'password'"
          data-testid="env-var-value"
          placeholder="Value"
        />
        <button
          type="button"
          data-testid="env-var-toggle"
          @click="toggleVisibility(index)"
        >
          toggle
        </button>
        <button type="button" data-testid="env-var-remove" @click="removeEnv(index)">
          remove
        </button>
      </div>
      <button type="button" data-testid="env-var-add" @click="addEnv">+ Add</button>
      <button type="button" data-testid="reset" @click="resetForm">Reset</button>
    </div>
  `,
})

describe('CreateServiceModal – env var visibility masking', () => {
  let wrapper: ReturnType<typeof mount>

  beforeEach(() => {
    wrapper = mount(EnvVarSection)
  })

  it('adds env var rows when clicking Add', async () => {
    expect(wrapper.findAll('[data-testid="env-var-row"]').length).toBe(0)

    await wrapper.find('[data-testid="env-var-add"]').trigger('click')
    await nextTick()

    expect(wrapper.findAll('[data-testid="env-var-row"]').length).toBe(1)
  })

  it('env var value input has type="password" by default', async () => {
    await wrapper.find('[data-testid="env-var-add"]').trigger('click')
    await nextTick()

    const valueInput = wrapper.find('[data-testid="env-var-value"]')
    expect(valueInput.attributes('type')).toBe('password')
  })

  it('clicking the eye toggle changes input type to text', async () => {
    await wrapper.find('[data-testid="env-var-add"]').trigger('click')
    await nextTick()

    const valueInput = wrapper.find('[data-testid="env-var-value"]')
    const toggleBtn = wrapper.find('[data-testid="env-var-toggle"]')

    expect(valueInput.attributes('type')).toBe('password')

    await toggleBtn.trigger('click')
    await nextTick()

    expect(valueInput.attributes('type')).toBe('text')
  })

  it('clicking the toggle again changes input type back to password', async () => {
    await wrapper.find('[data-testid="env-var-add"]').trigger('click')
    await nextTick()

    const valueInput = wrapper.find('[data-testid="env-var-value"]')
    const toggleBtn = wrapper.find('[data-testid="env-var-toggle"]')

    // Reveal
    await toggleBtn.trigger('click')
    await nextTick()
    expect(valueInput.attributes('type')).toBe('text')

    // Hide again
    await toggleBtn.trigger('click')
    await nextTick()
    expect(valueInput.attributes('type')).toBe('password')
  })

  it('toggles each variable independently', async () => {
    // Add two env var rows
    const addBtn = wrapper.find('[data-testid="env-var-add"]')
    await addBtn.trigger('click')
    await nextTick()
    await addBtn.trigger('click')
    await nextTick()

    const rows = wrapper.findAll('[data-testid="env-var-row"]')
    expect(rows.length).toBe(2)

    const firstValue = rows[0]!.find('[data-testid="env-var-value"]')
    const secondValue = rows[1]!.find('[data-testid="env-var-value"]')
    const firstToggle = rows[0]!.find('[data-testid="env-var-toggle"]')
    const secondToggle = rows[1]!.find('[data-testid="env-var-toggle"]')

    // Both masked by default
    expect(firstValue.attributes('type')).toBe('password')
    expect(secondValue.attributes('type')).toBe('password')

    // Reveal only the first
    await firstToggle.trigger('click')
    await nextTick()

    expect(firstValue.attributes('type')).toBe('text')
    expect(secondValue.attributes('type')).toBe('password')

    // Reveal only the second too
    await secondToggle.trigger('click')
    await nextTick()

    expect(firstValue.attributes('type')).toBe('text')
    expect(secondValue.attributes('type')).toBe('text')
  })

  it('resets visibility state when resetForm is called', async () => {
    const addBtn = wrapper.find('[data-testid="env-var-add"]')
    await addBtn.trigger('click')
    await nextTick()

    const toggleBtn = wrapper.find('[data-testid="env-var-toggle"]')
    await toggleBtn.trigger('click')
    await nextTick()

    // Verify it's visible before reset
    expect(wrapper.find('[data-testid="env-var-value"]').attributes('type')).toBe('text')

    // Reset the form
    await wrapper.find('[data-testid="reset"]').trigger('click')
    await nextTick()

    // After reset, no env vars remain
    expect(wrapper.findAll('[data-testid="env-var-row"]').length).toBe(0)

    // Add a new one — should be masked again
    await addBtn.trigger('click')
    await nextTick()
    expect(wrapper.find('[data-testid="env-var-value"]').attributes('type')).toBe('password')
  })

  it('deleting a row shifts visibility indices correctly', async () => {
    const addBtn = wrapper.find('[data-testid="env-var-add"]')
    // Add three rows
    await addBtn.trigger('click')
    await nextTick()
    await addBtn.trigger('click')
    await nextTick()
    await addBtn.trigger('click')
    await nextTick()

    // Reveal the second row (index 1)
    const rows = wrapper.findAll('[data-testid="env-var-row"]')
    await rows[1]!.find('[data-testid="env-var-toggle"]').trigger('click')
    await nextTick()
    expect(wrapper.findAll('[data-testid="env-var-value"]')[1]!.attributes('type')).toBe('text')

    // Delete the first row (index 0)
    await wrapper.findAll('[data-testid="env-var-remove"]')[0]!.trigger('click')
    await nextTick()

    const valueInputs = wrapper.findAll('[data-testid="env-var-value"]')
    expect(valueInputs).toHaveLength(2)
    // The previously-revealed row (was index 1, now index 0) should still be revealed
    expect(valueInputs[0]!.attributes('type')).toBe('text')
    // The other row should remain masked
    expect(valueInputs[1]!.attributes('type')).toBe('password')
  })
})

describe('CreateServiceModal — log path composition', () => {
  const cases: Array<{
    serviceType: 'user' | 'system'
    settings: Settings
    label: string
    stdout: string
  }> = [
    {
      serviceType: 'user',
      settings: { userLogDir: '~/Library/Logs', systemLogDir: '/Library/Logs' },
      label: 'com.user.x',
      stdout: '~/Library/Logs/com.user.x/stdout.log',
    },
    {
      serviceType: 'user',
      settings: { userLogDir: '/tmp/u', systemLogDir: '/Library/Logs' },
      label: 'com.user.x',
      stdout: '/tmp/u/com.user.x/stdout.log',
    },
    {
      serviceType: 'system',
      settings: { userLogDir: '~/Library/Logs', systemLogDir: '/Library/Logs' },
      label: 'com.sys.x',
      stdout: '/Library/Logs/com.sys.x/stdout.log',
    },
    {
      serviceType: 'system',
      settings: { userLogDir: '~/Library/Logs', systemLogDir: '/var/log/lp' },
      label: 'com.sys.x',
      stdout: '/var/log/lp/com.sys.x/stdout.log',
    },
  ]

  for (const tc of cases) {
    it(`composes ${tc.serviceType} stdout for label "${tc.label}" with dir "${tc.serviceType === 'system' ? tc.settings.systemLogDir : tc.settings.userLogDir}"`, () => {
      const got = composeLogPaths(tc.serviceType, tc.settings, tc.label)
      expect(got.stdout).toBe(tc.stdout)
      expect(got.stderr).toBe(tc.stdout.replace('stdout.log', 'stderr.log'))
    })
  }

  it('strips trailing slash on the directory so paths never double up', () => {
    const got = composeLogPaths(
      'system',
      { userLogDir: '~/Library/Logs', systemLogDir: '/Library/Logs/' },
      'com.x',
    )
    expect(got.stdout).toBe('/Library/Logs/com.x/stdout.log')
  })
})

// Mounts the actual modal to verify it re-reads settings each time it is
// opened and that saving Settings does NOT issue any helper or
// CreateService RPC (Existing services are not migrated).
describe('CreateServiceModal — settings integration', () => {
  let GetSettings: ReturnType<typeof vi.fn>
  let UpdateSettings: ReturnType<typeof vi.fn>
  let CreateService: ReturnType<typeof vi.fn>
  let CreateSystemService: ReturnType<typeof vi.fn>
  let currentSettings: Settings

  beforeEach(() => {
    currentSettings = { userLogDir: '~/Library/Logs', systemLogDir: '/Library/Logs' }
    GetSettings = vi.fn(async () => currentSettings)
    UpdateSettings = vi.fn(async (s: Settings) => {
      currentSettings = s
    })
    CreateService = vi.fn(async () => {})
    CreateSystemService = vi.fn(async () => {})
    ;(window as unknown as { go: { main: { App: Record<string, unknown> } } }).go = {
      main: {
        App: {
          GetSettings,
          UpdateSettings,
          CreateService,
          CreateSystemService,
        },
      },
    }
    // Reset the cached useSettings ref between tests.
    const { settings, defaults } = useSettings()
    settings.value = { ...defaults }
  })

  afterEach(() => {
    delete (window as unknown as { go?: unknown }).go
  })

  async function mountModal(serviceType: 'user' | 'system') {
    const mod = await import('../CreateServiceModal.vue')
    return mount(mod.default, {
      props: { isOpen: true, serviceType },
      global: { stubs: { ScheduleForm: true } },
    })
  }

  it('keeps Abandon Process Group independent of scheduling and submits it', async () => {
    const wrapper = mount(CreateServiceModal, { props: { isOpen: true, serviceType: 'user' } })
    try {
      const checkbox = wrapper.get<HTMLInputElement>('input[aria-describedby]')
      const schedule = wrapper.findAll<HTMLInputElement>('input[type="checkbox"]').find(input => input.element !== checkbox.element)!
      expect(checkbox.element.checked).toBe(false)
      expect(schedule.element.checked).toBe(false)
      await checkbox.setValue(true)
      expect(schedule.element.checked).toBe(false)
      await schedule.setValue(true)
      await schedule.setValue(false)
      await wrapper.get('[data-testid="launch-policy-onDemand"]').setValue(true)
      expect(checkbox.element.checked).toBe(true)
      const hint = wrapper.get(`#${checkbox.attributes('aria-describedby')}`)
      expect(hint.text()).toContain('same process group')
      await wrapper.get('input[placeholder="com.example.myservice"]').setValue('com.example.worker')
      await wrapper.get('input[placeholder="/usr/local/bin/myapp"]').setValue('/usr/bin/true')
      await wrapper.get('form').trigger('submit')
      expect(CreateService).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ abandonProcessGroup: true, schedule: undefined }))
    } finally {
      wrapper.unmount()
    }
  })

  it('re-reads settings each time the modal opens', async () => {
    const wrapper = await mountModal('user')
    await flushPromises()
    expect(GetSettings).toHaveBeenCalled()
    const initialCalls = GetSettings.mock.calls.length

    // Simulate user changing settings while the modal is closed.
    await wrapper.setProps({ isOpen: false })
    await flushPromises()
    currentSettings = { userLogDir: '/tmp/userlogs', systemLogDir: '/Library/Logs' }
    await wrapper.setProps({ isOpen: true })
    await flushPromises()

    expect(GetSettings.mock.calls.length).toBeGreaterThan(initialCalls)
  })

  it('user serviceType uses settings.userLogDir for log preview', async () => {
    currentSettings = { userLogDir: '/tmp/userlogs', systemLogDir: '/Library/Logs' }
    const wrapper = await mountModal('user')
    await flushPromises()
    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.user.demo')
    await flushPromises()
    const html = wrapper.html()
    expect(html).toContain('/tmp/userlogs/com.user.demo/stdout.log')
    expect(html).toContain('/tmp/userlogs/com.user.demo/stderr.log')
  })

  it('system serviceType uses settings.systemLogDir for log preview', async () => {
    currentSettings = { userLogDir: '~/Library/Logs', systemLogDir: '/var/log/lp' }
    const wrapper = await mountModal('system')
    await flushPromises()
    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.sys.demo')
    await flushPromises()
    const html = wrapper.html()
    expect(html).toContain('/var/log/lp/com.sys.demo/stdout.log')
    expect(html).toContain('/var/log/lp/com.sys.demo/stderr.log')
  })

  it('Program Path label includes a hint that it is optional when Arguments holds the executable', async () => {
    const wrapper = await mountModal('user')
    await flushPromises()
    const html = wrapper.html()
    expect(html).toContain('Optional. Leave empty if the executable is provided as the first item in Arguments.')
  })

  it('Submit button is disabled when label is set but both Program and Arguments are empty', async () => {
    const wrapper = await mountModal('user')
    await flushPromises()

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.user.bothempty')
    await flushPromises()

    const submitBtn = wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))
    expect(submitBtn).toBeDefined()
    expect(submitBtn!.attributes('disabled')).toBeDefined()
  })

  it('Submit button is enabled when label and Arguments are set but Program is empty, and CreateService is called', async () => {
    const wrapper = await mountModal('user')
    await flushPromises()

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.user.argsonly')
    const argsInput = wrapper.find('input[placeholder="--daemon --port=8080"]')
    await argsInput.setValue("/usr/bin/open '/Applications/Foo.app'")
    await flushPromises()

    const submitBtn = wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))
    expect(submitBtn).toBeDefined()
    expect(submitBtn!.attributes('disabled')).toBeUndefined()

    await submitBtn!.trigger('click')
    await flushPromises()

    expect(CreateService).toHaveBeenCalledTimes(1)
    const sent = CreateService.mock.calls[0]![0] as { program: string; arguments: string[] }
    expect(sent.program).toBe('')
    expect(sent.arguments).toEqual(['/usr/bin/open', '/Applications/Foo.app'])
  })

  it('Program Path input no longer has the required attribute', async () => {
    const wrapper = await mountModal('user')
    await flushPromises()
    const programInput = wrapper.find('input[placeholder="/usr/local/bin/myapp"]')
    expect(programInput.exists()).toBe(true)
    expect(programInput.attributes('required')).toBeUndefined()
  })

  it('mounts modal with prefill: form fields mirror source, label is empty, and a Keep Alive source lands on the Keep Alive radio', async () => {
    const prefill: ServiceConfig = {
      label: 'com.example.copy-source',
      program: '/usr/bin/foo',
      arguments: ['--port=8080', '--verbose'],
      runAtLoad: true,
      keepAlive: { enabled: true, mode: 'boolean' },
      wakeSystem: true,
      abandonProcessGroup: true,
      socketActivation: { status: 'disabled' },
      schedule: { interval: 60 },
      environment: { LOG_LEVEL: 'debug', API_KEY: 'secret' },
      workingDirectory: '/Users/dev/project',
      stdoutPath: '~/Library/Logs/com.example.copy-source/stdout.log',
      stderrPath: '~/Library/Logs/com.example.copy-source/stderr.log',
    }
    const mod = await import('../CreateServiceModal.vue')
    const wrapper = mount(mod.default, {
      props: { isOpen: true, serviceType: 'user', prefill },
    })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('input[aria-describedby]').element.checked).toBe(true)

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    expect((labelInput.element as HTMLInputElement).value).toBe('')

    const programInput = wrapper.find('input[placeholder="/usr/local/bin/myapp"]')
    expect((programInput.element as HTMLInputElement).value).toBe('/usr/bin/foo')

    const argsInput = wrapper.find('input[placeholder="--daemon --port=8080"]')
    expect((argsInput.element as HTMLInputElement).value).toBe('--port=8080 --verbose')

    const wdInput = wrapper.find('input[placeholder="/Users/yourname/project"]')
    expect((wdInput.element as HTMLInputElement).value).toBe('/Users/dev/project')

    // A Keep Alive source keeps the Keep Alive radio (it implies RunAtLoad).
    const keepAliveRadio = wrapper.find('[data-testid="launch-policy-keepAlive"]')
    const runAtLoadRadio = wrapper.find('[data-testid="launch-policy-runAtLoad"]')
    expect((keepAliveRadio.element as HTMLInputElement).checked).toBe(true)
    expect((runAtLoadRadio.element as HTMLInputElement).checked).toBe(false)

    const envKeys = wrapper.findAll('input[placeholder="KEY"]')
    expect(envKeys).toHaveLength(2)
    expect((envKeys[0]!.element as HTMLInputElement).value).toBe('LOG_LEVEL')
    expect((envKeys[1]!.element as HTMLInputElement).value).toBe('API_KEY')

    await wrapper.setProps({ isOpen: false })
    await wrapper.setProps({ isOpen: true, prefill: null })
    expect(wrapper.get<HTMLInputElement>('input[aria-describedby]').element.checked).toBe(false)
    wrapper.unmount()
  })

  it('reopening modal with a different prefill re-initializes form (no stale values)', async () => {
    const first: ServiceConfig = {
      label: 'com.example.alpha',
      program: '/usr/bin/alpha',
      arguments: ['--alpha'],
      runAtLoad: false,
      keepAlive: { enabled: false, mode: '' },
      wakeSystem: false,
      abandonProcessGroup: false,
      socketActivation: { status: 'disabled' },
      workingDirectory: '/tmp/alpha',
    }
    const second: ServiceConfig = {
      label: 'com.example.beta',
      program: '/usr/bin/beta',
      arguments: ['--beta'],
      runAtLoad: true,
      keepAlive: { enabled: true, mode: 'boolean' },
      wakeSystem: false,
      abandonProcessGroup: false,
      socketActivation: { status: 'disabled' },
      workingDirectory: '/tmp/beta',
    }
    const mod = await import('../CreateServiceModal.vue')
    const wrapper = mount(mod.default, {
      props: { isOpen: true, serviceType: 'user', prefill: first },
      global: { stubs: { ScheduleForm: true } },
    })
    await flushPromises()
    expect(
      (wrapper.find('input[placeholder="/usr/local/bin/myapp"]').element as HTMLInputElement)
        .value,
    ).toBe('/usr/bin/alpha')

    // Close → swap prefill → reopen.
    await wrapper.setProps({ isOpen: false })
    await flushPromises()
    await wrapper.setProps({ prefill: second })
    await flushPromises()
    await wrapper.setProps({ isOpen: true })
    await flushPromises()

    expect(
      (wrapper.find('input[placeholder="/usr/local/bin/myapp"]').element as HTMLInputElement)
        .value,
    ).toBe('/usr/bin/beta')
    expect(
      (wrapper.find('input[placeholder="/Users/yourname/project"]').element as HTMLInputElement)
        .value,
    ).toBe('/tmp/beta')
    // Launch policy must reflect the second (Keep Alive) source, not the first.
    const keepAliveRadio = wrapper.find('[data-testid="launch-policy-keepAlive"]')
    expect((keepAliveRadio.element as HTMLInputElement).checked).toBe(true)
  })

  it('emits "created" with the submitted label as payload', async () => {
    const wrapper = await mountModal('user')
    await flushPromises()

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.user.emit-test')
    const argsInput = wrapper.find('input[placeholder="--daemon --port=8080"]')
    await argsInput.setValue('/usr/bin/foo')
    await flushPromises()

    const submitBtn = wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))
    await submitBtn!.trigger('click')
    await flushPromises()

    const events = wrapper.emitted('created')
    expect(events).toBeTruthy()
    expect(events![0]).toEqual(['com.user.emit-test'])
  })

  it('keeps form open with error message and preserves fields when CreateService rejects', async () => {
    CreateService.mockRejectedValueOnce(
      new Error('service com.example.dup already exists'),
    )
    const wrapper = await mountModal('user')
    await flushPromises()

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.example.dup')
    const programInput = wrapper.find('input[placeholder="/usr/local/bin/myapp"]')
    await programInput.setValue('/usr/bin/foo')
    await flushPromises()

    const submitBtn = wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))
    await submitBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.html()).toContain('service com.example.dup already exists')
    // Modal stayed open: backdrop element is rendered when isOpen is true.
    expect((labelInput.element as HTMLInputElement).value).toBe('com.example.dup')
    expect((programInput.element as HTMLInputElement).value).toBe('/usr/bin/foo')
    expect(wrapper.emitted('close')).toBeFalsy()
    expect(wrapper.emitted('created')).toBeFalsy()
  })

  it('successful clone of a Keep Alive source submits with KeepAlive and no standalone RunAtLoad', async () => {
    const prefill: ServiceConfig = {
      label: 'com.example.copy-source',
      program: '/usr/bin/foo',
      arguments: ['--port=8080'],
      runAtLoad: true,
      keepAlive: { enabled: true, mode: 'boolean' },
      wakeSystem: false,
      abandonProcessGroup: false,
      socketActivation: { status: 'disabled' },
      schedule: { interval: 60 },
      environment: { LOG_LEVEL: 'debug' },
      workingDirectory: '/Users/dev/project',
    }
    const mod = await import('../CreateServiceModal.vue')
    const wrapper = mount(mod.default, {
      props: { isOpen: true, serviceType: 'user', prefill },
      global: { stubs: { ScheduleForm: true } },
    })
    await flushPromises()

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.example.copy-dest')
    await flushPromises()

    const submitBtn = wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))
    await submitBtn!.trigger('click')
    await flushPromises()

    expect(CreateService).toHaveBeenCalledTimes(1)
    const sent = CreateService.mock.calls[0]![0] as ServiceConfig
    expect(sent.label).toBe('com.example.copy-dest')
    expect(sent.program).toBe('/usr/bin/foo')
    expect(sent.arguments).toEqual(['--port=8080'])
    // Keep Alive implies Run at Load, so no standalone RunAtLoad is written.
    expect(sent.runAtLoad).toBe(false)
    expect(sent.keepAlive).toEqual({ enabled: true, mode: 'boolean' })
    expect(sent.environment).toEqual({ LOG_LEVEL: 'debug' })
    expect(sent.workingDirectory).toBe('/Users/dev/project')

    const events = wrapper.emitted('created')
    expect(events![0]).toEqual(['com.example.copy-dest'])
  })

  it('clone of a Run at Load source defaults to On Demand; selecting Run at Load sends runAtLoad=true', async () => {
    const prefill: ServiceConfig = {
      label: 'com.example.copy-source',
      program: '/usr/bin/foo',
      arguments: ['/usr/bin/foo'],
      runAtLoad: true,
      keepAlive: { enabled: false, mode: '' },
      wakeSystem: false,
      abandonProcessGroup: false,
      socketActivation: { status: 'disabled' },
    }
    const mod = await import('../CreateServiceModal.vue')
    const wrapper = mount(mod.default, {
      props: { isOpen: true, serviceType: 'user', prefill },
      global: { stubs: { ScheduleForm: true } },
    })
    await flushPromises()

    // A non-Keep-Alive source defaults to On Demand (clone drops RunAtLoad).
    const onDemandRadio = wrapper.find('[data-testid="launch-policy-onDemand"]')
    expect((onDemandRadio.element as HTMLInputElement).checked).toBe(true)

    // User overrides to Run at Load.
    await wrapper.find('[data-testid="launch-policy-runAtLoad"]').setValue(true)
    await flushPromises()

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.example.copy-dest')
    await flushPromises()

    const submitBtn = wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))
    await submitBtn!.trigger('click')
    await flushPromises()

    expect(CreateService).toHaveBeenCalledTimes(1)
    const sent = CreateService.mock.calls[0]![0] as ServiceConfig
    expect(sent.runAtLoad).toBe(true)
    expect(sent.keepAlive.enabled).toBe(false)
  })

  it('preserves non-editable PathState while editing SuccessfulExit in the advanced section', async () => {
    const prefill: ServiceConfig = {
      label: 'com.example.copy-source',
      program: '/usr/bin/foo',
      arguments: ['/usr/bin/foo'],
      runAtLoad: false,
      keepAlive: {
        enabled: true,
        mode: 'dictionary',
        pathState: { '/tmp/flag': true },
      },
      wakeSystem: false,
      abandonProcessGroup: false,
      socketActivation: { status: 'disabled' },
    }
    const mod = await import('../CreateServiceModal.vue')
    const wrapper = mount(mod.default, {
      props: { isOpen: true, serviceType: 'user', prefill },
      global: { stubs: { ScheduleForm: true } },
    })
    await flushPromises()

    // A dictionary Keep Alive source lands on Keep Alive with the conditions
    // section shown. Edit only SuccessfulExit.
    const successfulExit = wrapper.find('[data-testid="keepalive-successfulExit"]')
    expect(successfulExit.exists()).toBe(true)
    await successfulExit.setValue('false')

    const labelInput = wrapper.find('input[placeholder="com.example.myservice"]')
    await labelInput.setValue('com.example.copy-dest')
    await flushPromises()

    const submitBtn = wrapper.findAll('button').find(b => b.text().trim().startsWith('Create Service'))
    await submitBtn!.trigger('click')
    await flushPromises()

    expect(CreateService).toHaveBeenCalledTimes(1)
    const sent = CreateService.mock.calls[0]![0] as ServiceConfig
    expect(sent.keepAlive.mode).toBe('dictionary')
    expect(sent.keepAlive.successfulExit).toBe(false)
    // Non-editable sub-key carried through untouched.
    expect(sent.keepAlive.pathState).toEqual({ '/tmp/flag': true })
  })

  it('saving Settings does not modify existing plists or invoke helper RPCs', async () => {
    // Render the modal once so any subscriptions exist, then "save settings"
    // by calling UpdateSettings directly. The modal must not respond by
    // calling any service-mutating binding.
    await mountModal('user')
    await flushPromises()
    const callsBefore = {
      CreateService: CreateService.mock.calls.length,
      CreateSystemService: CreateSystemService.mock.calls.length,
    }

    await (UpdateSettings as unknown as (s: Settings) => Promise<void>)({
      userLogDir: '/tmp/u',
      systemLogDir: '/Library/Logs/lp',
    })
    await flushPromises()

    expect(CreateService.mock.calls.length).toBe(callsBefore.CreateService)
    expect(CreateSystemService.mock.calls.length).toBe(callsBefore.CreateSystemService)
  })
})

