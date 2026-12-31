<template>
  <div class="space-y-1 text-sm">
    <label class="flex items-center gap-2">
      <input
        type="checkbox"
        data-testid="rotate-logs"
        :checked="available && enabled"
        :disabled="!available"
        @change="enabled = ($event.target as HTMLInputElement).checked"
      >
      Automatically rotate log files
    </label>
    <p v-if="!available" class="text-xs text-gray-400">A log path is required.</p>
    <p class="text-xs text-gray-400">
      A shared hourly LaunchAgent checks logs in your home folder at 10 MB (not a size limit) and keeps five gzip archives per file.
      Rotation affects all writers to a shared file, even services that opt out. Concurrent writes can be lost.
    </p>
  </div>
</template>

<script setup lang="ts">
defineProps<{ available: boolean }>()
const enabled = defineModel<boolean>({ required: true })
</script>
