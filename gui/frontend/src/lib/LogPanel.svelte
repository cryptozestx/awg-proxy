<script>
  import { onMount } from 'svelte';
  import { GetLogs } from '../../wailsjs/go/main/App.js';

  export let lines = [];

  let lastLines = '';
  let ref;

  onMount(async () => {
    lastLines = await GetLogs();
  });

  $: if (ref && lines.length) {
    ref.scrollTop = ref.scrollHeight;
  }
</script>

<div class="log-card">
  <div class="row">
    <strong>Лог (последние 100 строк)</strong>
    <button on:click={async () => (lastLines = await GetLogs())}>Очистить</button>
  </div>
  <pre class="log-pre" bind:this={ref}>{lines.join('\n') || lastLines}</pre>
</div>

<style>
  .row { display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px; }
</style>
