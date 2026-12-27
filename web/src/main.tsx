import "./showing"; // first: in the showcase's frame it closes the way to the real data
import "./signInReturn"; // before the router reads the address
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { stackTablesOnPhones } from "./phoneTables";
import "./styles.css";
import "./uiSize"; // a chosen UI size, before the first paint

stackTablesOnPhones();
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
