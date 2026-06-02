<script>
  export let running = false;
  export let transitioning = false;
  export let since = '';
  export let configName = '';

  $: color = running ? '#22c55e' : transitioning ? '#9ca3af' : '#ef4444';
  $: label = running ? 'Включён' : transitioning ? 'Запуск…' : 'Выключен';
</script>

<div class="indicator" aria-label={`Proxy status: ${label}`}>
  <span class="dot" style={`background:${color}`}></span>
  <span class="label">{label}</span>
  {#if since}
    <span class="since">с {since}</span>
  {/if}
  {#if configName}
    <span class="config">· {configName}</span>
  {/if}
</div>

<style>
  .indicator { display: inline-flex; align-items: center; gap: 8px; }
  .dot { width: 12px; height: 12px; border-radius: 50%; }
  .label { font-weight: 500; }
  .since, .config { color: #a1a1aa; font-size: 12px; }
</style>
