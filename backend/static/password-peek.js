document.addEventListener("click", event => {
  if (!(event.target instanceof Element)) return;
  const button = event.target.closest("[data-password-peek-for]");
  if (!button) return;

  const input = document.getElementById(button.dataset.passwordPeekFor);
  if (!(input instanceof HTMLInputElement)) return;

  const reveal = input.type === "password";
  input.type = reveal ? "text" : "password";
  const action = reveal ? "Hide" : "Show";
  const label = button.dataset.passwordLabel || "password";
  button.textContent = action;
  button.setAttribute("aria-label", `${action} ${label}`);
  button.setAttribute("aria-pressed", String(reveal));
  button.title = `${action} ${label}`;
});
