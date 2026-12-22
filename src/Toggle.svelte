<script>
  import { uiStore } from './store.js';

  // Reusable store-bound checkbox for the settings panels. Keeps the original input
  // id so vanilla readers (getElementById(id).checked) stay unchanged. Fires
  // the render hook on change.
  export let id;
  export let label;
  export let key;
  export let render = true;
  export let hook = null;

  function onChange() {
    if (render && typeof window.__horstScheduleRender === 'function') window.__horstScheduleRender();
    if (hook && typeof window[hook] === 'function') window[hook]();
  }
</script>

<label class="setting-check">
  <input type="checkbox" class="form-check-input" {id} autocomplete="off" bind:checked={$uiStore[key]} on:change={onChange} />{label}
</label>
