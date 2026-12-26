<script>
  import { uiStore } from './store.js';
  import { settings } from './settings.js';

  // Locator input (Maidenhead locator, callsign or city), store-bound but
  // DOM-readable. Keeps id="qth" so all
  // getElementById('qth').value readers + the form-submit/keydown listeners
  // are unchanged. External writers call window.__horstSetQTH to keep the
  // store in sync. Persists the 'qth' key for autostart.
  // A text without a digit is a city name in the making (static/place-search.js),
  // so the place from before the edit stays saved.
  let savedBefore = '';
  function onFocus() {
    try { savedBefore = settings.getItem('qth') || ''; } catch (_) {}
  }
  // A start saves its place while the field keeps the focus.
  window.__horstQthSaved = (qth) => { savedBefore = qth; };
  function onInput() {
    const text = $uiStore.qth.trim();
    const isCity = text !== '' && !/\d/.test(text);
    try { settings.setItem('qth', isCity ? savedBefore : $uiStore.qth); } catch (_) {}
    if (typeof window.__horstQthInput === 'function') window.__horstQthInput();
  }
</script>

<input type="text" id="qth" class="form-control" bind:value={$uiStore.qth} on:input={onInput} on:focus={onFocus}
       autocomplete="off" placeholder="e.g. JO32"
       title="Maidenhead locator (JO32 or JO32WE), callsign or city" />
