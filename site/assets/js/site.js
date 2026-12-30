// The site works without this file: the menu opens with HTML alone. This only adds other ways to close it.

// The Escape key closes the menu and returns the focus to its button. In the search panel, Escape closes that
// panel only.
document.addEventListener("keydown", (event) => {
  const menu = document.querySelector("details.menu[open]");
  if (event.key !== "Escape" || !menu || document.querySelector("dialog[open]")) return;
  menu.open = false;
  menu.querySelector("summary").focus();
});

// On the landing page, the menu is a panel over a part of the page: a click outside it closes it, and so does
// the focus when it leaves the header, so that the panel never hides what has the focus.
const landingMenu = document.querySelector(".home details.menu");
if (landingMenu) {
  document.addEventListener("click", (event) => {
    if (!landingMenu.contains(event.target)) landingMenu.open = false;
  });
  document.addEventListener("focusin", (event) => {
    if (!event.target.closest(".site-header")) landingMenu.open = false;
  });
}
