<script>
  import { createEventDispatcher } from 'svelte';

  export let rules = [];

  const dispatch = createEventDispatcher();

  let newType = 'domain';
  let newValue = '';
  let error = '';

  function submit() {
    error = '';
    if (!newValue.trim()) {
      error = 'Value is required';
      return;
    }
    dispatch('add', { type: newType, value: newValue.trim() });
    newValue = '';
  }
</script>

<div class="add-form">
  <select bind:value={newType}>
    <option value="domain">Domain</option>
    <option value="ip">IP</option>
    <option value="cidr">CIDR</option>
  </select>
  <input
    placeholder={newType === 'domain' ? '*.example.*' : newType === 'ip' ? '203.0.113.10' : '198.51.100.0/24'}
    bind:value={newValue}
    on:keydown={(e) => e.key === 'Enter' && submit()}
  />
  <button on:click={submit}>Добавить</button>
</div>

{#if error}
  <div class="error">{error}</div>
{/if}

<table>
  <thead>
    <tr><th>Тип</th><th>Значение</th><th></th></tr>
  </thead>
  <tbody>
    {#each rules as r (r.id)}
      <tr>
        <td>{r.type}</td>
        <td>{r.value}</td>
        <td><button class="danger" on:click={() => dispatch('remove', r.id)}>Удалить</button></td>
      </tr>
    {/each}
  </tbody>
</table>

<style>
  .error { color: #fca5a5; font-size: 12px; margin-bottom: 8px; }
</style>
