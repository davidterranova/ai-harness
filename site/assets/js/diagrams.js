// Draws the Mermaid diagrams of a page. Only a page that holds one loads this file and Mermaid
// (layouts/baseof.html). The source of a diagram stays in the page: it shows while this has not run, and
// when the diagram cannot be drawn.
const darkMode = matchMedia("(prefers-color-scheme: dark)");
const diagramSources = [...document.querySelectorAll("code.language-mermaid")].map((code) => code.parentElement);

// The colours are those of the palette (css/site.css), in the set the device's setting picks now.
function diagramConfig() {
  const palette = getComputedStyle(document.documentElement);
  const colour = (name) => palette.getPropertyValue(name).trim();
  return {
    startOnLoad: false,
    securityLevel: "strict",
    suppressErrorRendering: true,
    theme: "base",
    themeVariables: {
      background: colour("--page"),
      primaryColor: colour("--surface"),
      primaryBorderColor: colour("--text-secondary"),
      primaryTextColor: colour("--text"),
      mainBkg: colour("--surface"),
      nodeBorder: colour("--text-secondary"),
      nodeTextColor: colour("--text"),
      textColor: colour("--text"),
      titleColor: colour("--text"),
      lineColor: colour("--text-secondary"),
      edgeLabelBackground: colour("--page"),
      flowchartEdgeLabelColor: colour("--text"),
      stateEdgeLabelColor: colour("--text"),
      dropShadow: "none",
      fontFamily: getComputedStyle(document.body).fontFamily,
      fontSize: "16px",
    },
  };
}

async function drawDiagram(source, id) {
  const area = source.parentElement;
  const drawing = document.createElement("div");
  let drawn = false;
  try {
    mermaid.initialize(diagramConfig());
    drawing.className = "drawing";
    drawing.innerHTML = (await mermaid.render(id, source.textContent)).svg;
    const image = drawing.querySelector("svg");
    image.setAttribute("aria-label", area.getAttribute("aria-label"));
    // Its natural size, whatever the kind of diagram: the area scrolls, the drawing never shrinks.
    image.setAttribute("width", image.viewBox.baseVal.width);
    image.setAttribute("height", image.viewBox.baseVal.height);
    image.style.maxWidth = "none";
    drawn = true;
  } catch (error) {
    console.error("This diagram cannot be drawn, so its source shows:", error);
  }
  area.querySelector(".drawing")?.remove();
  if (drawn) area.append(drawing);
  source.hidden = drawn;
}

// Waits until the font of the text has loaded or failed: Mermaid measures the labels, which must be in the
// font they are shown in. Without the file, that is the system font.
async function diagramFont() {
  try {
    await document.fonts.load(`16px ${getComputedStyle(document.body).fontFamily}`);
  } catch (error) {
    console.error("The font cannot be loaded, so the diagrams use the system font:", error);
  }
}

// One round at a time, after the font: a change of mode during a round waits for its end.
let diagramRounds = diagramFont();
function drawDiagrams() {
  diagramRounds = diagramRounds.then(async () => {
    for (const [i, source] of diagramSources.entries()) await drawDiagram(source, `mermaid-drawing-${i}`);
  });
}

darkMode.addEventListener("change", drawDiagrams);
drawDiagrams();
