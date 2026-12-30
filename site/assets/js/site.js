// The site works without this file: the menu opens with HTML alone. This only adds the Escape key, which
// closes the phone menu and returns the focus to its button. In the search panel, Escape closes that panel only.
document.addEventListener("keydown", (event) => {
  const menu = document.querySelector("details.menu[open]");
  if (event.key !== "Escape" || !menu || document.querySelector("dialog[open]")) return;
  menu.open = false;
  menu.querySelector("summary").focus();
});
