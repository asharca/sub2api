import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'

const apiMocks = vi.hoisted(() => ({
  showError: vi.fn(),
  showSuccess: vi.fn(),
  getAccessWindows: vi.fn(),
  updateAccessWindows: vi.fn(),
  getAllIncludingInactive: vi.fn(),
  getAll: vi.fn(),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: {
      getAccessWindows: apiMocks.getAccessWindows,
      updateAccessWindows: apiMocks.updateAccessWindows,
    },
    groups: {
      getAllIncludingInactive: apiMocks.getAllIncludingInactive,
      getAll: apiMocks.getAll,
    },
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: apiMocks.showError,
    showSuccess: apiMocks.showSuccess,
  }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, string | number>) => {
        if (params) {
          return key.replace(/\{(\w+)\}/g, (_, k) => String(params[k] ?? ''))
        }
        return key
      },
    }),
  }
})

vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: {
    name: 'BaseDialog',
    props: ['show', 'title', 'width'],
    template: '<div v-if="show"><slot /><slot name="footer" /></div>',
  },
}))

import UserAccessWindowsModal from '../UserAccessWindowsModal.vue'

function makeUser() {
  return { id: 9, email: 'user@example.com' } as any
}

const sampleGroups = [
  { id: 48, name: 'gpt-20x', platform: 'openai', status: 'active' } as any,
]

async function mountAndOpen() {
  const w = mount(UserAccessWindowsModal, {
    props: { show: false, user: makeUser(), allGroups: sampleGroups },
  })
  await w.setProps({ show: true })
  await flushPromises()
  return w
}

describe('UserAccessWindowsModal', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    apiMocks.getAccessWindows.mockResolvedValue({ access_windows: [] })
    apiMocks.updateAccessWindows.mockResolvedValue({ access_windows: [] })
  })

  it('loads rules, adds a rule, and saves normalized payload', async () => {
    const w = await mountAndOpen()
    expect(w.text()).toContain('admin.users.accessWindows.empty')

    const addBtn = w.findAll('button').find((b) => b.text().includes('admin.users.accessWindows.addRule'))!
    await addBtn.trigger('click')

    await w.find('select').setValue('48')
    const modelsInput = w.find('input[type="text"]')
    await modelsInput.setValue('gpt-6.3-astra, claude-*')

    const monBtn = w.findAll('button').find((b) => b.text() === 'admin.users.accessWindows.days.mon')!
    await monBtn.trigger('click')

    const saveBtn = w.findAll('button').find((b) => b.text() === 'common.save')!
    await saveBtn.trigger('click')
    await flushPromises()

    expect(apiMocks.updateAccessWindows).toHaveBeenCalledWith(9, [
      {
        group_id: 48,
        models: ['gpt-6.3-astra', 'claude-*'],
        weekdays: [1],
        start_time: '09:00',
        end_time: '22:00',
        timezone: 'Asia/Shanghai',
        enabled: true,
        notes: '',
      },
    ])
    expect(apiMocks.showSuccess).toHaveBeenCalled()
    expect(w.emitted('close')).toBeTruthy()
  })

  it('blocks saving when start_time equals end_time', async () => {
    apiMocks.getAccessWindows.mockResolvedValue({
      access_windows: [
        {
          id: 1,
          user_id: 9,
          group_id: null,
          models: [],
          weekdays: [],
          start_time: '09:00',
          end_time: '09:00',
          timezone: 'Asia/Shanghai',
          enabled: true,
          notes: '',
        },
      ],
    })
    const w = await mountAndOpen()
    const saveBtn = w.findAll('button').find((b) => b.text() === 'common.save')!
    await saveBtn.trigger('click')
    expect(apiMocks.updateAccessWindows).not.toHaveBeenCalled()
    expect(apiMocks.showError).toHaveBeenCalledWith('admin.users.accessWindows.errors.sameTime')
  })

  it('disables save when initial load fails to prevent accidental wipe', async () => {
    apiMocks.getAccessWindows.mockRejectedValue(new Error('network error'))
    const w = await mountAndOpen()
    const saveBtn = w.findAll('button').find((b) => b.text() === 'common.save')!
    expect(saveBtn.attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('admin.users.accessWindows.retry')
  })

  it('shows overnight badge when end_time is earlier than start_time', async () => {
    apiMocks.getAccessWindows.mockResolvedValue({
      access_windows: [
        {
          id: 2,
          user_id: 9,
          group_id: null,
          models: [],
          weekdays: [],
          start_time: '22:00',
          end_time: '06:00',
          timezone: 'Asia/Shanghai',
          enabled: true,
          notes: '',
        },
      ],
    })
    const w = await mountAndOpen()
    expect(w.text()).toContain('admin.users.accessWindows.overnightBadge')
  })
})
