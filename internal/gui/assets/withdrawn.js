// The line over the Providers list about a withdrawn plugin still on.
// app.js imports this when /api/providers names any (withdrawn), so it
// weighs nothing on the core for everyone else.

// withdrawnLine: a withdrawn plugin still on. Beside the plugin to use
// instead, which has every account it has (the owner's screenshot, 11-21:
// agy-cli signed in, still told to use it), its requests still go out
// through the withdrawn one, so the line says so and turns it off; off,
// it is kept with its sign-ins and can be turned on again from Plugins.
// Otherwise it says the risk and leads to the plugin to use instead.
window.withdrawnLine = function (w) {
  const go = el("button", "text action", t("Use {name}", { name: w.instead }));
  go.onclick = () => openPlugins("agy");
  return depLine("withdrawn", t("{name}'s plugin can get your account suspended", { name: w.name }), t("{name} runs your own agy, but Google may still suspend an account it sees used from another agent.", { name: w.instead }), go);
};
