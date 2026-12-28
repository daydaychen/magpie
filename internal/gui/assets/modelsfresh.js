// The state read again while a plugin's account offers the models from
// before its sign-in (state.fetching, provider.PluginListsComing): the
// rows get the account's own once the plugins answer (#8562, wcqqq1214).
// app.js imports this only while the state says so, so it weighs nothing
// on the core.
let timer = null;
window.modelsFreshNow = function () {
  if (timer || !state?.fetching) return;
  timer = setTimeout(async () => {
    timer = null;
    if (document.hidden || document.querySelector(".pop:not([hidden]):not(#pop)") || (pick && !pick.modelPicker)) return modelsFreshNow();
    const was = state;
    let next;
    try { next = await api("state"); } catch { return modelsFreshNow(); }
    if (state !== was) return modelsFreshNow();
    if (JSON.stringify(next.unlisted) === JSON.stringify(state.unlisted)) state.fetching = next.fetching;
    else state = { ...state, unlisted: next.unlisted, fetching: next.fetching };
    modelsFreshNow();
  }, 2500);
};
