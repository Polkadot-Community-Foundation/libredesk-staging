<template>
  <div class="flex items-center gap-2 px-1 pb-2 text-xs text-muted-foreground">
    <Sparkles class="w-3.5 h-3.5 shrink-0" />
    <span class="truncate">{{ $t('ai.draftRating.prompt') }}</span>
    <Button
      v-for="option in options"
      :key="option"
      type="button"
      size="xs"
      variant="outline"
      class="text-xs"
      :disabled="submitting"
      @click="rate(option)"
    >
      {{ $t(`ai.draftRating.${option}`) }}
    </Button>
    <button
      type="button"
      class="ml-auto shrink-0 hover:text-foreground"
      :aria-label="$t('ai.draftRating.dismiss')"
      @click="emit('done')"
    >
      <X class="w-3.5 h-3.5" />
    </button>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Sparkles, X } from 'lucide-vue-next'
import { Button } from '@shared-ui/components/ui/button'
import { handleHTTPError } from '@shared-ui/utils/http.js'
import { EMITTER_EVENTS } from '@main/constants/emitterEvents.js'
import { useEmitter } from '@main/composables/useEmitter'
import api from '@main/api'

const props = defineProps({ draftId: { type: Number, required: true } })
const emit = defineEmits(['done'])
const { t } = useI18n()
const emitter = useEmitter()
const options = ['good', 'okay', 'bad']
const submitting = ref(false)

const rate = async (rating) => {
  if (submitting.value) return
  submitting.value = true
  try {
    await api.rateAIDraft(props.draftId, rating)
    emitter.emit(EMITTER_EVENTS.SHOW_TOAST, { description: t('ai.draftRating.thanks') })
    emit('done')
  } catch (error) {
    emitter.emit(EMITTER_EVENTS.SHOW_TOAST, {
      variant: 'destructive',
      description: handleHTTPError(error).message
    })
  } finally {
    submitting.value = false
  }
}
</script>
