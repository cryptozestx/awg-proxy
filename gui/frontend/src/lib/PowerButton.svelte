<script>
  export let running = false;
  export let disabled = false;
  export let onClick = () => {};
</script>

<button class="power" class:on={running} on:click={onClick} {disabled}>
  {running ? '⏻  ВЫКЛ' : '⏻  ВКЛ'}
</button>

<style>
  .power {
    width: 160px;
    height: 64px;
    font-size: 18px;
    font-weight: 600;
    background: #27272a;
  }
  .power.on { background: #16a34a; }
  .power.on:hover { background: #15803d; }
</style>
