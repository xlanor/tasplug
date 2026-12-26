import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { HttpApi } from "./api";
import "./style.css";

async function start() {
  const api = import.meta.env.MODE === "demo" ? new (await import("./demo")).DemoApi() : new HttpApi();
  const root = document.getElementById("root");
  if (!root) throw new Error("page has no root element");
  createRoot(root).render(
    <StrictMode>
      <App api={api} />
    </StrictMode>,
  );
}

void start();
