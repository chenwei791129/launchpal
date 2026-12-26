<template>
  <div class="space-y-3" data-testid="socket-activation-form">
    <div v-if="socketActivation.status === 'unsupported'">
      <p class="text-sm text-gray-400 mb-1">Socket Activation</p>
      <p class="px-3 py-2 bg-surface-500 rounded text-gray-400 text-xs" data-testid="socket-unsupported">
        This service has socket settings that this form cannot edit. They are kept unchanged when you save. See the Inspect tab for details.
      </p>
    </div>
    <template v-else>
      <div>
        <label class="flex items-center gap-2 text-sm text-gray-300">
          <input
            v-model="enabled"
            type="checkbox"
            class="rounded bg-surface-400 border-surface-100"
            data-testid="socket-enabled"
            :aria-describedby="`${id}-hint`"
          >
          Enable Socket Activation
        </label>
        <p :id="`${id}-hint`" class="mt-1 pl-6 text-xs text-gray-400">
          launchd listens on a TCP port and starts one process per connection. The program must support inetd mode: serve a single connection over stdin/stdout (e.g. <code>sshd -i</code>). Replies must go to the connection, so enabling this removes the stdout log path.
        </p>
      </div>

      <div v-if="enabled" class="space-y-3 pl-6">
        <div>
          <label :for="`${id}-port`" class="block text-sm text-gray-400 mb-1">Port or Service Name *</label>
          <input
            :id="`${id}-port`"
            v-model.trim="port"
            type="text"
            placeholder="2222 or ssh"
            data-testid="socket-port"
            :aria-invalid="portError !== ''"
            :aria-describedby="portError ? `${id}-port-error` : undefined"
            class="w-full px-3 py-2 bg-surface-400 border border-surface-100 rounded text-gray-100 placeholder-gray-500 focus:outline-none focus:border-primary-500"
          >
          <p v-if="portError" :id="`${id}-port-error`" class="text-xs text-red-400 mt-1" data-testid="socket-port-error">{{ portError }}</p>
        </div>
        <div>
          <label :for="`${id}-address`" class="block text-sm text-gray-400 mb-1">Listen Address</label>
          <input
            :id="`${id}-address`"
            v-model.trim="address"
            type="text"
            placeholder="127.0.0.1"
            data-testid="socket-address"
            :aria-describedby="`${id}-address-hint`"
            class="w-full px-3 py-2 bg-surface-400 border border-surface-100 rounded text-gray-100 placeholder-gray-500 focus:outline-none focus:border-primary-500"
          >
          <p :id="`${id}-address-hint`" class="text-xs text-gray-400 mt-1">Leave empty to listen on all interfaces, which other devices on your network can reach.</p>
        </div>
        <p v-if="launchPolicy !== 'onDemand'" class="text-xs text-yellow-400" data-testid="socket-policy-hint">
          Set Launch Policy to On Demand. Run at Load and Keep Alive also start the program without a connection.
        </p>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import type { SocketActivation } from '~/types/wails'
import type { LaunchPolicy } from '~/utils/launchPolicy'
import { socketPortError } from '~/utils/socketActivation'

const props = defineProps<{ launchPolicy: LaunchPolicy, sourcePort?: string }>()
const socketActivation = defineModel<SocketActivation>({ required: true })

const id = useId()

const enabled = computed({
  get: () => socketActivation.value.status === 'enabled',
  set: (on) => {
    socketActivation.value = { ...socketActivation.value, status: on ? 'enabled' : 'disabled' }
  },
})

const port = computed({
  get: () => socketActivation.value.port ?? '',
  set: (v) => { socketActivation.value = { ...socketActivation.value, port: v } },
})

const address = computed({
  get: () => socketActivation.value.address ?? '',
  set: (v) => { socketActivation.value = { ...socketActivation.value, address: v } },
})

const portError = computed(() => socketPortError(socketActivation.value, props.sourcePort))
</script>
