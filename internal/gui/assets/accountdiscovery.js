// Settings › Privacy › Sign-in pages (max2020 on Discord), drawn by app.js's
// renderSettings through modDraw the first time Settings shows them, out of
// the core.

window.renderSignInOpen = function (s, keep) {
  const box = $("#signInOpenList");
  const o = el("div", "row pref");
  o.id = "signInOpenRow";
  const ow = el("div", "who");
  ow.append(el("div", "name", t("Open sign-in pages in the browser")),
    el("div", "sub", t("Adding an account opens its sign-in page in your default browser. Off, magpie only shows the link, to copy into the browser you sign in with")));
  const ov = el("div", "val");
  ov.append(segsOO(!s.signInLinkOnly, (v) => savePrefs({ ...keep, signInLinkOnly: !v })));
  o.append(ow, ov);
  box.replaceChildren(o);
};
