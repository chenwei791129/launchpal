<template>
  <section class="bg-surface-300 p-5 rounded-lg space-y-3">
    <h2 class="text-lg font-medium text-white">User Log Rotation</h2>
    <p class="text-sm text-gray-400">
      One hourly LaunchAgent runs while you are logged in, even when LaunchPal is closed.
      Uninstall before removing the app. Logs and archives are preserved.
    </p>
    <p v-if="job" class="text-sm text-gray-300">
      Configured services: {{ job.count }} <span v-if="job.pending">· Update pending</span>
    </p>
    <p v-if="error || job?.error" role="alert" class="text-sm text-red-400">{{ error || job?.error }}</p>
    <div v-if="job?.count || job?.error" class="flex items-center gap-4 text-sm">
      <button :disabled="busy" class="text-primary-400" @click="refresh('sync')">Sync rotator</button>
      <button v-if="!confirming" :disabled="busy" class="text-red-400" @click="confirming = true">Uninstall</button>
      <template v-else>
        <span>Disable rotation for all User Services?</span>
        <button :disabled="busy" class="text-red-400" @click="refresh('remove')">Confirm uninstall</button>
        <button :disabled="busy" @click="confirming = false">Cancel</button>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { RotationInstallation } from '~/types/wails'

const job = ref<RotationInstallation>()
const confirming = ref(false)
const error = ref('')
const busy = ref(false)

async function refresh(action?: 'sync' | 'remove') {
  const app = window.go?.main?.App
  if (!app?.GetUserRotationInstallation) return
  busy.value = true
  error.value = ''
  try {
    if (action === 'sync') await app.SyncUserRotation()
    if (action === 'remove') await app.UninstallUserRotation()
    job.value = await app.GetUserRotationInstallation()
  } catch (e) {
    error.value = String(e)
  } finally {
    busy.value = false
    confirming.value = false
  }
}

onMounted(() => refresh())
</script>
