// The admin stage list's progress towards the edit form of the stage named
// name: "no row" until the list shows it, "opening" once its edit button is
// clicked, "ready" once the form shows the stage's API hostname. The admin
// interface nests its elements in shadow roots.
(name) => {
  const all = (root) => [...root.querySelectorAll("*")].flatMap((e) => [e, ...(e.shadowRoot ? all(e.shadowRoot) : [])]);
  const elements = all(document);
  const hostname = elements.find((e) => e.matches("input[name=apiHostname]"));
  if (hostname?.value) return "ready";
  if (window.__stageEditClicked) return "opening";
  const row = elements.find((e) => e.matches("tr") && [...e.querySelectorAll("td div")].some((d) => d.textContent.trim() === name));
  const edit = row && all(row).find((e) => e.matches(".ak-c-table__actions button, .ak-c-table__actions [role=button]"));
  if (!edit) return `no row on ${location.pathname}${location.search}${location.hash}, ${elements.filter((e) => e.matches("tr")).length} rows`;
  edit.click();
  window.__stageEditClicked = true;
  return "opening";
}
