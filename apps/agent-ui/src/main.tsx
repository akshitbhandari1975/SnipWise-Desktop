import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "@fontsource-variable/bricolage-grotesque/wght.css";
import "@fontsource/instrument-serif/latin-400.css";
import "@snipwise/design-system/tokens.css";
import "./tailwind.css";
import "./styles.css";
import { App } from "./App";
import { IslandTray } from "./IslandTray";
const island = new URLSearchParams(window.location.search).get("surface") === "island";
if (island) document.documentElement.classList.add("island-document");

const root = document.getElementById("root");
if (!root) throw new Error("Missing root element");

createRoot(root).render(
  <StrictMode>
    {island ? <IslandTray /> : <App />}
  </StrictMode>,
);
