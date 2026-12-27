// A small message at the bottom that goes away by itself. Only for something that you just did,
// or that just finished. A problem never shows here, because it must stay.
import { h } from './ui.js';

const place = h('div', { class: 'toasts', role: 'status' });
let timer = 0;

const close = () => {
  clearTimeout(timer);
  place.replaceChildren();
};

// action is a link in it, like ['Undo', () => ...].
export function toast(text, action) {
  if (!place.isConnected) document.body.append(place);
  close();
  const wait = () => {
    clearTimeout(timer);
    timer = setTimeout(close, action ? 5000 : 3000);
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
