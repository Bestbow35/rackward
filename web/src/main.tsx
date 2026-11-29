import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { stackTablesOnPhones } from "./phoneTables";
import "./styles.css";

stackTablesOnPhones();
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
