// Everything goes through text nodes and attributes, never innerHTML: file
// names come from the server, and this page can run commands as root there.
const build = (element, props, children) => {
  for (const [name, value] of Object.entries(props)) {
    if (name.startsWith('on')) element.addEventListener(name.slice(2), value);
    else if (value === true) element.setAttribute(name, '');
    else if (value !== false && value != null) element.setAttribute(name, value);
  }
  element.append(...children.filter((child) => child != null && child !== false));
  return element;
};

export const h = (tag, props = {}, ...children) => build(document.createElement(tag), props, children);
export const svg = (tag, props = {}, ...children) => build(document.createElementNS('http://www.w3.org/2000/svg', tag), props, children);
export const $ = (selector, from = document) => from.querySelector(selector);

export function size(bytes) {
  for (const unit of ['B', 'KB', 'MB']) {
    if (bytes < 1000) return `${bytes.toFixed(unit === 'MB' ? 1 : 0)} ${unit}`;
    bytes /= 1000;
  }
  return `${bytes.toFixed(1)} GB`;
}

export const files = (count) => `${count} ${count === 1 ? 'file' : 'files'}`;
