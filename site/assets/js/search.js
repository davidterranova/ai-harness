// The search: a panel over the page (layouts/_partials/search-panel.html) that searches the data the build
// writes (layouts/home.search.json). That text holds HTML samples: it enters the page as text only.
const searchButton = document.querySelector(".search-button");
const searchPanel = document.querySelector("dialog.search");
const searchField = searchPanel.querySelector("input");
const searchLimit = 20; // the results listed

let searchLoad = null; // the loading of the data, once started
let searchRecords = null; // the data, once loaded

function showSearch(message, results = [], more = "") {
  searchPanel.querySelector(".search-message").textContent = message;
  searchPanel.querySelector(".search-results").replaceChildren(...results);
  searchPanel.querySelector(".search-more").textContent = more;
}

async function loadSearch() {
  showSearch("Loading the search…");
  try {
    const response = await fetch(searchPanel.dataset.records);
    if (!response.ok) throw new Error(`the server answers ${response.status}`);
    searchRecords = await response.json();
  } catch (error) {
    console.error("The search data cannot be loaded:", error);
    searchLoad = null; // the next opening tries again
    showSearch("Search is unavailable. Use the menu to find a page.");
    return;
  }
  updateSearch();
}

// The records that hold every word, those with the words in their titles first. A page's title alone does
// not make each of its sections a result: a section holds at least one of the words itself.
function findRecords(records, words) {
  const patterns = words.map((word) => new RegExp(word, "iu"));
  const every = (text) => patterns.every((pattern) => pattern.test(text));
  const rank = ({ page, section }) => (every(section) ? 0 : every(`${page} ${section}`) ? 1 : 2);
  return records
    .filter(({ page, section, text }) =>
      every(`${page} ${section} ${text}`) && patterns.some((pattern) => pattern.test(`${section} ${text}`)))
    .map((record) => ({ record, rank: rank(record) }))
    .sort((a, b) => a.rank - b.rank)
    .map(({ record }) => record);
}

// The part of a text around its first match, cut between words.
function extractOf(text, pattern) {
  const at = Math.max(0, text.search(pattern));
  let start = 0;
  if (at > 60) {
    const space = text.indexOf(" ", at - 60);
    start = space >= 0 && space < at ? space + 1 : at;
  }
  let end = text.length;
  if (end > at + 140) {
    const space = text.lastIndexOf(" ", at + 140);
    end = space > at ? space : at + 140;
  }
  return (start > 0 ? "…" : "") + text.slice(start, end) + (end < text.length ? "…" : "");
}

function searchPart(name, ...content) {
  const part = document.createElement("span");
  part.className = name;
  part.append(...content); // a string becomes a text node
  return part;
}

function searchResult({ page, section, url, text }, words) {
  const pattern = words.join("|");
  const extract = extractOf(text, new RegExp(pattern, "iu"));
  const marked = [];
  let last = 0;
  for (const match of extract.matchAll(new RegExp(pattern, "giu"))) {
    const word = document.createElement("strong");
    word.textContent = match[0];
    marked.push(extract.slice(last, match.index), word);
    last = match.index + match[0].length;
  }
  marked.push(extract.slice(last));

  const link = document.createElement("a");
  link.href = url;
  link.append(searchPart("search-page", page));
  if (section !== page) link.append(" ", searchPart("search-section", section));
  link.append(" ", searchPart("search-extract", ...marked));
  const item = document.createElement("li");
  item.append(link);
  return item;
}

function updateSearch() {
  if (!searchRecords) return; // loading or unavailable, as the message says
  const query = searchField.value.trim();
  if (!query) {
    showSearch("Type a word, for example: budget");
    return;
  }
  const words = query.split(/\s+/).map((word) => word.replace(/[\\^$.*+?()[\]{}|/]/g, "\\$&"));
  const found = findRecords(searchRecords, words);
  if (found.length === 0) {
    showSearch(`No result for "${query}". Try another word, or use the menu.`);
    return;
  }
  showSearch(
    found.length === 1 ? "1 result" : `${found.length} results`,
    found.slice(0, searchLimit).map((record) => searchResult(record, words)),
    found.length > searchLimit ? `Showing ${searchLimit} of ${found.length}. Add a word to narrow the list.` : "",
  );
  searchPanel.querySelector(".search-scroll").scrollTop = 0;
}

searchButton.addEventListener("click", () => {
  // Closing a dialog gives the focus back to what had it, and Safari does not focus a clicked button.
  searchButton.focus({ preventScroll: true });
  searchPanel.showModal(); // Escape closes it, and the page behind keeps its place
  searchField.focus();
  searchLoad ??= loadSearch();
});

searchField.addEventListener("input", updateSearch);

searchPanel.addEventListener("click", (event) => {
  const result = event.target.closest(".search-results a");
  if (!result && !event.target.closest(".search-close")) return;
  searchPanel.close();
  // The result's link then opens the section. On the current page no page loads, so an open phone menu
  // would stay over that section.
  const menu = document.querySelector("details.menu[open]");
  if (result && menu) menu.open = false;
});

// The page behind is out of reach, but Tab would leave the panel for the browser's own buttons.
searchPanel.addEventListener("keydown", (event) => {
  if (event.key !== "Tab") return;
  const stops = [...searchPanel.querySelectorAll("button, input, a")];
  const [from, to] = event.shiftKey ? [stops[0], stops.at(-1)] : [stops.at(-1), stops[0]];
  if (document.activeElement !== from) return;
  event.preventDefault();
  to.focus();
});

searchButton.hidden = false;
