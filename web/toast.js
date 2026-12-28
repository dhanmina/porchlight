// A small message at the bottom that goes away by itself. Only for something that you just did,
// that just finished, or for a press that did not work. A problem of a thing never shows here,
// because it must stay.
import { h } from './ui.js';

const place = h('div', { class: 'toasts', role: 'status' });
let timer = 0;

const close = () => {
  clearTimeout(timer);
  place.replaceChildren();
};

// action is a link in it, like ['Undo', () => ...].
export function toast(text, action, seconds = action ? 5 : 3) {
  if (!place.isConnected) document.body.append(place);
  close();
  const wait = () => {
    clearTimeout(timer);
    timer = setTimeout(close, seconds * 1000);
  };
  const press = () => {
    close();
    action[1]();
  };
  place.append(
    h(
      'div',
      // It stays while someone is about to press it.
      { class: 'toast', onpointerenter: () => clearTimeout(timer), onpointerleave: wait },
      h('span', {}, text),
      action && h('button', { class: 'link', type: 'button', onclick: press }, action[0]),
    ),
  );
  wait();
}
