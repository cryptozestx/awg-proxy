<script>
  import { onMount } from 'svelte';
  import {
    GetState, ImportConfig, GetRules, AddRule, RemoveRule,
    ImportRules, StartProxy, StopProxy
  } from '../wailsjs/go/app/App.js';
  import { PickConfigFile, PickRulesFile } from '../wailsjs/go/main/Picker.js';
  import { EventsOn } from '../wailsjs/runtime/runtime.js';
  import StatusIndicator from './lib/StatusIndicator.svelte';
  import PowerButton from './lib/PowerButton.svelte';
  import RulesTable from './lib/RulesTable.svelte';
  import LogPanel from './lib/LogPanel.svelte';

  let state = { configPath: '', configName: '', rulesCount: 0, running: false, runningSince: null };
  let rules = [];
  let logLines = [];
  let toast = '';

  function flash(text, kind = '') {
    toast = { text, kind };
    setTimeout(() => (toast = ''), 4000);
  }

  async function refresh() {
    state = await GetState();
    rules = await GetRules();
  }

  async function importConfig() {
    try {
      const file = await PickConfigFile();
      if (!file) return;
      await ImportConfig(file);
      await refresh();
      flash(`Конфигурация импортирована: ${state.configName || file.split(/[\\/]/).pop()}`);
    } catch (e) {
      flash(String(e), 'error');
    }
  }

  async function importRules() {
    try {
      const file = await PickRulesFile();
      if (!file) return;
      const result = await ImportRules(file);
      await refresh();
      flash(`Добавлено ${result.added}, пропущено ${result.skipped}${result.errors?.length ? ', ошибок ' + result.errors.length : ''}`);
    } catch (e) {
      flash(String(e), 'error');
    }
  }

  async function toggle() {
    try {
      if (state.running) {
        await StopProxy();
        await refresh();
      } else {
        if (!state.configPath) {
          flash('Импортируйте конфигурацию', 'error');
          return;
        }
        await StartProxy();
        await refresh();
      }
    } catch (e) {
      flash(String(e), 'error');
    }
  }

  onMount(() => {
    refresh();
    EventsOn('proxyStateChanged', (payload) => {
      state = { ...state, running: !!payload.running, runningSince: payload.since || null };
    });
    EventsOn('rulesChanged', refresh);
  });
</script>

<main class="window">
  <header class="header">
    <div class="title">
      <span>● AWG Proxy</span>
    </div>
    <div class="actions">
      <button on:click={importConfig}>Импорт .conf</button>
    </div>
  </header>

  <section class="status-card">
    <StatusIndicator
      running={state.running}
      since={state.runningSince ? new Date(state.runningSince).toLocaleTimeString() : ''}
      configName={state.configName}
    />
    <PowerButton
      running={state.running}
      disabled={!state.configPath && !state.running}
      onClick={toggle}
    />
  </section>

  <section class="rules-card">
    <div class="row">
      <strong>Правила исключения</strong>
      <button on:click={importRules}>Импорт…</button>
    </div>
    <RulesTable
      {rules}
      on:add={async (e) => {
        try { await AddRule(e.detail); await refresh(); }
        catch (err) { flash(String(err), 'error'); }
      }}
      on:remove={async (e) => { await RemoveRule(e.detail); await refresh(); }}
    />
  </section>

  <LogPanel bind:lines={logLines} />
</main>

{#if toast}
  <div class="toast {toast.kind}">{toast.text}</div>
{/if}
