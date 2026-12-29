// A problem that the owner knows about: "I know" or "Remind me" was pressed.
import { ask } from './ui.js';
import { notSaved, tell } from './toast.js';

export const isKnown = (p) => p.choices.includes('undo');
export const knownWords = (p) =>
  p.next
    ? `Next reminder ${p.next}.`
    : p.by
      ? `${p.by} knows it. No more reminders.`
      : 'You know it. No more reminders.';

export const tellAgain = (app, p) => async (e) => {
  const button = e.currentTarget;
  button.disabled = true;
  try {
    await ask('POST', `problems/${p.id}/undo`);
    await app.refresh();
    tell({ key: 'problem ' + p.id, title: `Messages about ${p.name} come again` });
  } catch (err) {
    notSaved(err.message);
    button.disabled = false;
  }
};
