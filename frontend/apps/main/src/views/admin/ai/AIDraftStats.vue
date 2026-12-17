<template>
  <AdminSplitLayout>
    <template #content>
      <div class="flex gap-2 mb-5">
        <Button
          v-for="d in periods"
          :key="d"
          size="sm"
          :variant="d === days ? 'default' : 'outline'"
          @click="setDays(d)"
        >
          {{ $t('admin.ai.draftStats.lastDays', { days: d }) }}
        </Button>
      </div>

      <LoadingOverlay :loading="isLoading" reserve-height>
        <div v-if="stats" class="space-y-6">
          <div class="grid grid-cols-2 lg:grid-cols-4 gap-3">
            <div v-for="tile in tiles" :key="tile.key" class="box p-4">
              <div class="text-xs text-muted-foreground">{{ tile.label }}</div>
              <div class="text-2xl font-semibold mt-1">{{ tile.value }}</div>
              <div v-if="tile.note" class="text-xs text-muted-foreground mt-1">{{ tile.note }}</div>
            </div>
          </div>

          <div v-if="stats.agents.length" class="box overflow-x-auto">
            <table class="w-full text-sm">
              <thead class="text-xs text-muted-foreground text-left">
                <tr>
                  <th class="p-3 font-medium">{{ $t('globals.terms.agent') }}</th>
                  <th v-for="col in agentColumns" :key="col.key" class="p-3 font-medium text-right">
                    {{ col.label }}
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="a in stats.agents" :key="a.agent_id" class="border-t">
                  <td class="p-3">{{ a.agent_name || '-' }}</td>
                  <td
                    v-for="col in agentColumns"
                    :key="col.key"
                    class="p-3 text-right tabular-nums"
                  >
                    {{ col.format(a) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else class="text-sm text-muted-foreground">{{ $t('admin.ai.draftStats.empty') }}</p>
        </div>
      </LoadingOverlay>
    </template>

    <template #help>
      <p>{{ $t('admin.ai.draftStats.help') }}</p>
    </template>
  </AdminSplitLayout>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import AdminSplitLayout from '@/layouts/admin/AdminSplitLayout.vue'
import LoadingOverlay from '@main/components/layout/LoadingOverlay.vue'
import { Button } from '@shared-ui/components/ui/button/index.js'
import { useEmitter } from '@/composables/useEmitter.js'
import { EMITTER_EVENTS } from '@/constants/emitterEvents.js'
import { handleHTTPError } from '@shared-ui/utils/http.js'
import api from '@/api'

const { t } = useI18n()
const emitter = useEmitter()
const periods = [7, 30, 90]
const days = ref(30)
const stats = ref(null)
const isLoading = ref(false)

const pct = (sent, value) => (sent ? `${value}%` : '-')

const tiles = computed(() => {
  const s = stats.value
  return [
    { key: 'drafts', label: t('admin.ai.draftStats.drafts'), value: s.drafts },
    {
      key: 'used',
      label: t('admin.ai.draftStats.used'),
      value: pct(s.sent, s.used_pct),
      note: t('admin.ai.draftStats.usedNote', { sent: s.sent })
    },
    {
      key: 'kept',
      label: t('admin.ai.draftStats.kept'),
      value: pct(s.sent, s.avg_kept_pct),
      note: t('admin.ai.draftStats.keptNote')
    },
    {
      key: 'ratings',
      label: t('admin.ai.draftStats.ratings'),
      value: `${s.good} / ${s.okay} / ${s.bad}`,
      note: t('admin.ai.draftStats.ratingsNote', { unrated: s.unrated })
    }
  ]
})

const agentColumns = computed(() => [
  { key: 'drafts', label: t('admin.ai.draftStats.drafts'), format: (a) => a.drafts },
  { key: 'good', label: t('ai.draftRating.good'), format: (a) => a.good },
  { key: 'okay', label: t('ai.draftRating.okay'), format: (a) => a.okay },
  { key: 'bad', label: t('ai.draftRating.bad'), format: (a) => a.bad },
  { key: 'used', label: t('admin.ai.draftStats.used'), format: (a) => pct(a.sent, a.used_pct) },
  { key: 'kept', label: t('admin.ai.draftStats.kept'), format: (a) => pct(a.sent, a.avg_kept_pct) }
])

const load = async () => {
  try {
    isLoading.value = true
    const resp = await api.getAIDraftStats(days.value)
    stats.value = resp.data.data
  } catch (error) {
    emitter.emit(EMITTER_EVENTS.SHOW_TOAST, {
      variant: 'destructive',
      description: handleHTTPError(error).message
    })
  } finally {
    isLoading.value = false
  }
}

const setDays = (d) => {
  days.value = d
  load()
}

onMounted(load)
</script>
