// Keep the original asset URL so existing documentation links continue to work.
const main = document.querySelector('main');
function add(parent, tag, text) {
  const node = document.createElement(tag);
  node.textContent = text;
  parent.append(node);
  return node;
}
async function render() {
  const spec = await (await fetch('openapi.json')).json();
  document.title = spec.info.title;
  add(main, 'h1', spec.info.title);
  add(main, 'p', spec.info.description);
  for (const [path, methods] of Object.entries(spec.paths)) {
    for (const [method, operation] of Object.entries(methods)) {
      const details = add(main, 'details', '');
      const summary = add(details, 'summary', '');
      add(summary, 'strong', method.toUpperCase());
      summary.append('/v1' + path);
      add(details, 'h2', operation.summary);
      add(details, 'p', operation.description);
      add(details, 'pre', JSON.stringify(operation, null, 2));
    }
  }
}
render().catch(() => add(main, 'p', 'Could not load the API reference.'));
