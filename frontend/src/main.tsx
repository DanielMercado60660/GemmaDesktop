import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import { ConfirmationProvider } from "./components/Confirmation";
import "./styles.css";
import "./workbench.css";
ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <ConfirmationProvider>
      <App />
    </ConfirmationProvider>
  </React.StrictMode>,
);
