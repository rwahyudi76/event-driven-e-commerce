"use client";

import { Toaster } from "react-hot-toast";

export function ToastProvider() {
  return (
    <Toaster
      position="bottom-right"
      toastOptions={{
        duration: 4000,
        style: {
          background: "#262a30",
          color: "#e0e2ea",
          borderRadius: "0.25rem",
          fontSize: "13px",
          fontFamily: "var(--font-inter), Inter, system-ui, sans-serif",
          border: "none",
          boxShadow: "0 4px 24px rgba(0,0,0,0.5)",
        },
        success: {
          iconTheme: {
            primary: "#4edea3",
            secondary: "#101419",
          },
        },
        error: {
          iconTheme: {
            primary: "#ffb4ab",
            secondary: "#101419",
          },
        },
      }}
    />
  );
}
