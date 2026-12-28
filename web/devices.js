// Which devices are signed in, for when one is lost or sold.
import { h, ask } from './ui.js';
import { choice } from './rows.js';
import { dayName } from './autobackup.js';
import { tell } from './toast.js';

function list() {
  const place = h('div');
  const load = async () => {
    const all = await ask('GET', 'devices');
    const out = (id, title) => async () => {
      await ask('DELETE', 'devices/' + id);
      await load();
      tell({ title });
    };
    const leave = async () => {
      await ask('POST', 'logout');
      location.href = '/';
    };
    const others = all.filter((d) => !d.here).length;
    place.replaceChildren(
      ...all.map((d) =>
        choice({
          name: d.name || 'A device from before',
          help: d.here ? 'This device' : d.last ? 'Last here ' + dayName(d.last) : 'It signed in before v1.18',
          field: h(
            'button',
            {
              class: 'button',
              type: 'button',
              onclick: d.here ? leave : out(d.id, `${d.name || 'That device'} is signed out`),
            },
            'Sign out',
          ),
        }),
      ),
      ...(others > 1
        ? [
            h(
              'div',
              { class: 'choice' },
              h(
                'button',
                { class: 'link', type: 'button', onclick: out('others', 'All other devices are signed out') },
                'Sign out all others',
              ),
            ),
          ]
        : []),
    );
  };
  load().catch((e) => place.replaceChildren(h('p', { class: 'wrong-text', role: 'alert' }, e.message)));
  return place;
}

export const devicesRow = (page) =>
  choice({
    name: 'Signed-in devices',
    help: 'Sign out this one, or one that you lost',
    field: h(
      'button',
      {
        class: 'button',
        type: 'button',
        onclick: (e) =>
          page.open(
            'Signed-in devices',
            'If you lost one, sign it out and change your password too.',
            list,
            e.currentTarget,
          ),
      },
      'Show',
    ),
  });
