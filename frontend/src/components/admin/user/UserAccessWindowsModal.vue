<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.accessWindows.title')"
    width="wide"
    @close="$emit('close')"
  >
    <div v-if="user" class="space-y-4">
      <p class="text-sm text-gray-600 dark:text-gray-400">
        {{ t('admin.users.accessWindows.subtitle', { email: user.email }) }}
      </p>

      <div
        class="rounded-xl border border-blue-200 bg-blue-50 px-4 py-3 text-xs leading-5 text-blue-800 dark:border-blue-500/30 dark:bg-blue-500/10 dark:text-blue-200"
      >
        {{ t('admin.users.accessWindows.hint') }}
      </div>

      <div v-if="loading" class="py-10 text-center text-sm text-gray-500">
        {{ t('common.loading') }}
      </div>

      <div
        v-else-if="loadFailed"
        class="rounded-xl border border-red-200 bg-red-50 px-4 py-6 text-center text-sm text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
      >
        <p class="mb-3">{{ t('admin.users.accessWindows.loadFailed') }}</p>
        <button type="button" class="btn btn-secondary text-sm" @click="load">
          {{ t('admin.users.accessWindows.retry') }}
        </button>
      </div>

      <div v-else class="space-y-3">
        <div
          v-if="rows.length === 0"
          class="rounded-xl border border-dashed border-gray-300 px-4 py-8 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400"
        >
          {{ t('admin.users.accessWindows.empty') }}
        </div>

        <div
          v-for="(row, index) in rows"
          :key="row.key"
          class="rounded-xl border border-gray-200 bg-gray-50/60 p-4 dark:border-dark-700 dark:bg-dark-800/40"
        >
          <div class="mb-3 flex items-center justify-between gap-3">
            <div class="flex items-center gap-3">
              <span class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t('admin.users.accessWindows.ruleLabel', { index: index + 1 }) }}
              </span>
              <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs text-gray-600 dark:text-gray-300">
                <input
                  v-model="row.enabled"
                  type="checkbox"
                  class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-600"
                />
                {{ t('admin.users.accessWindows.enabled') }}
              </label>
              <span
                v-if="isOvernight(row.start_time, row.end_time)"
                class="rounded-full bg-indigo-100 px-2 py-0.5 text-xs font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-200"
              >
                {{ t('admin.users.accessWindows.overnightBadge') }}
              </span>
            </div>
            <button
              type="button"
              class="text-xs font-medium text-red-600 hover:text-red-700 dark:text-red-400 dark:hover:text-red-300"
              @click="removeRow(index)"
            >
              {{ t('common.delete') }}
            </button>
          </div>

          <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.users.accessWindows.fields.group') }}
              </label>
              <select v-model="row.group_id_str" class="input w-full text-sm">
                <option value="">{{ t('admin.users.accessWindows.allGroups') }}</option>
                <option
                  v-if="row.group_id_str && !hasGroupOption(row.group_id_str)"
                  :value="row.group_id_str"
                >
                  #{{ row.group_id_str }}
                </option>
                <option v-for="group in groupOptions" :key="group.id" :value="String(group.id)">
                  {{ group.name }} (#{{ group.id }} · {{ group.platform }})
                </option>
              </select>
            </div>

            <div>
              <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.users.accessWindows.fields.models') }}
              </label>
              <input
                v-model="row.models_text"
                type="text"
                class="input w-full text-sm"
                :placeholder="t('admin.users.accessWindows.placeholders.models')"
              />
            </div>

            <div>
              <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.users.accessWindows.fields.timeRange') }}
              </label>
              <div class="flex items-center gap-2">
                <input v-model="row.start_time" type="time" class="input flex-1 text-sm" />
                <span class="text-sm text-gray-400">–</span>
                <input v-model="row.end_time" type="time" class="input flex-1 text-sm" />
              </div>
            </div>

            <div>
              <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.users.accessWindows.fields.timezone') }}
              </label>
              <input
                v-model="row.timezone"
                type="text"
                list="user-access-window-timezones"
                class="input w-full text-sm"
                placeholder="Asia/Shanghai"
              />
            </div>

            <div class="md:col-span-2">
              <div class="mb-1 flex items-center justify-between">
                <label class="text-xs font-medium text-gray-700 dark:text-gray-300">
                  {{ t('admin.users.accessWindows.fields.weekdays') }}
                </label>
                <span class="text-xs text-gray-400">
                  {{
                    row.weekdays.length === 0
                      ? t('admin.users.accessWindows.everyDay')
                      : t('admin.users.accessWindows.weekdaysHint')
                  }}
                </span>
              </div>
              <div class="flex flex-wrap gap-1.5">
                <button
                  v-for="day in weekdayOptions"
                  :key="day.value"
                  type="button"
                  :class="[
                    'rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors',
                    row.weekdays.includes(day.value)
                      ? 'border-primary-600 bg-primary-600 text-white'
                      : 'border-gray-300 bg-white text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700'
                  ]"
                  @click="toggleWeekday(row, day.value)"
                >
                  {{ t(day.labelKey) }}
                </button>
              </div>
            </div>

            <div class="md:col-span-2">
              <label class="mb-1 block text-xs font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.users.accessWindows.fields.notes') }}
              </label>
              <input
                v-model="row.notes"
                type="text"
                maxlength="500"
                class="input w-full text-sm"
                :placeholder="t('admin.users.accessWindows.placeholders.notes')"
              />
            </div>
          </div>
        </div>

        <datalist id="user-access-window-timezones">
          <option v-for="tz in commonTimezones" :key="tz" :value="tz" />
        </datalist>

        <div class="pt-1">
          <button type="button" class="btn btn-secondary text-sm" @click="addRow">
            + {{ t('admin.users.accessWindows.addRule') }}
          </button>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" @click="$emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          class="btn btn-primary"
          :disabled="submitting || loading || loadFailed"
          @click="onSave"
        >
          {{ submitting ? t('admin.users.accessWindows.saving') : t('common.save') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type { UserAccessWindow, UserAccessWindowInput } from '@/api/admin/users'
import type { AdminGroup, AdminUser } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'

interface AccessWindowRow {
  key: number
  group_id_str: string
  models_text: string
  weekdays: number[]
  start_time: string
  end_time: string
  timezone: string
  enabled: boolean
  notes: string
}

const DEFAULT_TIMEZONE = 'Asia/Shanghai'
const TIME_RE = /^([01]\d|2[0-3]):[0-5]\d$/

const commonTimezones = [
  'Asia/Shanghai',
  'Asia/Hong_Kong',
  'Asia/Singapore',
  'Asia/Tokyo',
  'UTC',
  'America/Los_Angeles',
  'America/New_York',
  'Europe/London',
  'Europe/Berlin'
]

const weekdayOptions = [
  { value: 1, labelKey: 'admin.users.accessWindows.days.mon' },
  { value: 2, labelKey: 'admin.users.accessWindows.days.tue' },
  { value: 3, labelKey: 'admin.users.accessWindows.days.wed' },
  { value: 4, labelKey: 'admin.users.accessWindows.days.thu' },
  { value: 5, labelKey: 'admin.users.accessWindows.days.fri' },
  { value: 6, labelKey: 'admin.users.accessWindows.days.sat' },
  { value: 7, labelKey: 'admin.users.accessWindows.days.sun' }
]

const props = defineProps<{
  show: boolean
  user: AdminUser | null
  allGroups?: AdminGroup[]
}>()

const emit = defineEmits<{
  close: []
  success: []
}>()

const { t } = useI18n()
const appStore = useAppStore()

let nextRowKey = 1
const loading = ref(false)
const loadFailed = ref(false)
const submitting = ref(false)
const rows = ref<AccessWindowRow[]>([])
const fetchedGroups = ref<AdminGroup[]>([])

const groupOptions = computed<AdminGroup[]>(() =>
  props.allGroups && props.allGroups.length > 0 ? props.allGroups : fetchedGroups.value
)

function hasGroupOption(groupIdStr: string): boolean {
  return groupOptions.value.some((g) => String(g.id) === groupIdStr)
}

function toRow(item: UserAccessWindow): AccessWindowRow {
  return {
    key: nextRowKey++,
    group_id_str: item.group_id == null ? '' : String(item.group_id),
    models_text: (item.models || []).join(', '),
    weekdays: Array.isArray(item.weekdays) ? [...item.weekdays].sort((a, b) => a - b) : [],
    start_time: item.start_time || '09:00',
    end_time: item.end_time || '22:00',
    timezone: item.timezone || DEFAULT_TIMEZONE,
    enabled: Boolean(item.enabled),
    notes: item.notes || ''
  }
}

function addRow() {
  rows.value.push({
    key: nextRowKey++,
    group_id_str: '',
    models_text: '',
    weekdays: [],
    start_time: '09:00',
    end_time: '22:00',
    timezone: DEFAULT_TIMEZONE,
    enabled: true,
    notes: ''
  })
}

function removeRow(index: number) {
  rows.value.splice(index, 1)
}

function toggleWeekday(row: AccessWindowRow, day: number) {
  const idx = row.weekdays.indexOf(day)
  if (idx >= 0) {
    row.weekdays.splice(idx, 1)
  } else {
    row.weekdays.push(day)
    row.weekdays.sort((a, b) => a - b)
  }
}

function isOvernight(start: string, end: string): boolean {
  return TIME_RE.test(start) && TIME_RE.test(end) && start > end
}

function parseModels(text: string): string[] {
  return text
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter((s) => s.length > 0)
}

async function ensureGroups() {
  if ((props.allGroups && props.allGroups.length > 0) || fetchedGroups.value.length > 0) {
    return
  }
  try {
    fetchedGroups.value = await adminAPI.groups.getAllIncludingInactive()
  } catch {
    try {
      fetchedGroups.value = await adminAPI.groups.getAll()
    } catch {
      // Fall back to numeric group IDs for any existing rule.
    }
  }
}

async function load() {
  if (!props.user) return
  loading.value = true
  loadFailed.value = false
  try {
    const [data] = await Promise.all([
      adminAPI.users.getAccessWindows(props.user.id),
      ensureGroups()
    ])
    rows.value = (data.access_windows || []).map(toRow)
  } catch {
    loadFailed.value = true
    rows.value = []
    appStore.showError(t('admin.users.accessWindows.loadFailed'))
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.show, props.user?.id] as const,
  ([show, userId]) => {
    if (show && userId) {
      void load()
    }
  }
)

async function onSave() {
  if (!props.user || loadFailed.value) return

  const payload: UserAccessWindowInput[] = []
  for (let i = 0; i < rows.value.length; i++) {
    const row = rows.value[i]
    const ruleNum = i + 1
    const start = row.start_time.trim()
    const end = row.end_time.trim()
    const tz = row.timezone.trim()

    if (!TIME_RE.test(start) || !TIME_RE.test(end)) {
      appStore.showError(t('admin.users.accessWindows.errors.invalidTime', { index: ruleNum }))
      return
    }
    if (start === end) {
      appStore.showError(t('admin.users.accessWindows.errors.sameTime', { index: ruleNum }))
      return
    }
    if (!tz) {
      appStore.showError(t('admin.users.accessWindows.errors.emptyTimezone', { index: ruleNum }))
      return
    }

    let groupId: number | null = null
    if (row.group_id_str !== '') {
      const parsed = Number(row.group_id_str)
      if (!Number.isInteger(parsed) || parsed <= 0) {
        appStore.showError(t('admin.users.accessWindows.errors.invalidGroup', { index: ruleNum }))
        return
      }
      groupId = parsed
    }

    payload.push({
      group_id: groupId,
      models: parseModels(row.models_text),
      weekdays: [...row.weekdays].sort((a, b) => a - b),
      start_time: start,
      end_time: end,
      timezone: tz,
      enabled: row.enabled,
      notes: row.notes.trim()
    })
  }

  submitting.value = true
  try {
    await adminAPI.users.updateAccessWindows(props.user.id, payload)
    appStore.showSuccess(t('admin.users.accessWindows.updateSuccess'))
    emit('success')
    emit('close')
  } catch (e: unknown) {
    const err = e as { response?: { data?: { message?: string } }; message?: string }
    appStore.showError(
      err?.response?.data?.message || err?.message || t('admin.users.accessWindows.updateFailed')
    )
  } finally {
    submitting.value = false
  }
}
</script>
