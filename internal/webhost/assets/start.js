(async () => {
  const status = document.getElementById("loading");
  // iPadOS resizes the visual viewport when the software keyboard opens.
  // Keep the writing surface inside it so the caret can scroll into view.
  const viewport = window.visualViewport;
  if (viewport) {
    const host = document.getElementById("mygo");
    const resize = () => {
      const covered = Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop);
      host.style.bottom = `max(env(safe-area-inset-bottom), ${covered}px)`;
    };
    viewport.addEventListener("resize", resize);
    viewport.addEventListener("scroll", resize);
    resize();
  }
  // WebView keyboard and native close events arrive through different queues.
  // Let pending input reach its frame before acknowledging a desktop close.
  window.muFinishWindow = async () => {
    if (!window.muFinishEditing) return "";
    if (document.visibilityState === "visible") {
      await new Promise(resolve => {
        const fallback = setTimeout(resolve, 250);
        requestAnimationFrame(() => setTimeout(() => {
          clearTimeout(fallback);
          resolve();
        }, 0));
      });
    }
    return window.muFinishEditing();
  };
  try {
    const runtime = new Go();
    const response = await fetch("app.wasm");
    if (!response.ok) throw new Error("The editor could not be loaded.");
    const { instance } = await WebAssembly.instantiateStreaming(response, runtime.importObject);
    await runtime.run(instance);
  } catch (error) {
    status.hidden = false;
    status.textContent = "Mu could not open this workspace. " + error.message;
  }
})();
