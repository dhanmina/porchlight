// Lets you drag the rows of a list by their grip, with a mouse, a finger or the arrow keys.
export function sortable(list, done) {
  let row = null;
  let startY = 0;
  let before = '';
  let scroller = 0;
  let lastY = 0;
  const order = () => [...list.children].map((r) => r.dataset.id).join();

  const follow = () => {
    row.style.transform = '';
    const top = row.getBoundingClientRect().top;
    row.style.transform = `translateY(${lastY - startY - (top - row.home)}px)`;
  };

  const move = (e) => {
    if (!row) return;
    lastY = e.clientY;
    follow();
    const mine = row.getBoundingClientRect();
    const middle = mine.top + mine.height / 2;
    for (const other of list.children) {
      if (other === row) continue;
      const box = other.getBoundingClientRect();
      const isAbove = other.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING;
      if (isAbove && middle < box.top + box.height / 2) {
        other.before(row);
        break;
      }
      if (!isAbove && middle > box.top + box.height / 2) other.after(row);
    }
    follow();
  };

  // Near the edge, the list scrolls along.
  const scroll = () => {
    if (!row) return;
    // On a computer the list scrolls inside its card, on a phone the whole page does.
    const card = list.closest('.sides > .card');
    const box = card && card.scrollHeight > card.clientHeight ? card : document.scrollingElement;
    const from = box === card ? card.getBoundingClientRect().top : 0;
    const to = box === card ? from + card.clientHeight : innerHeight - 50;
    const speed = lastY < from + 90 ? -9 : lastY > to - 60 ? 9 : 0;
    if (speed) {
      box.scrollTop += speed;
      move({ clientY: lastY });
    }
    scroller = requestAnimationFrame(scroll);
  };

  const drop = (keep) => {
    if (!row) return;
    cancelAnimationFrame(scroller);
    row.classList.remove('moving');
    row.style.transform = '';
    row = null;
    if (keep && order() !== before) done();
  };

  list.addEventListener('pointerdown', (e) => {
    const grip = e.target.closest('.grip');
    if (!grip || e.button) return;
    row = grip.closest('.mover');
    before = order();
    startY = lastY = e.clientY;
    row.home = row.getBoundingClientRect().top;
    row.classList.add('moving');
    list.setPointerCapture(e.pointerId);
    scroller = requestAnimationFrame(scroll);
  });
  list.addEventListener('pointermove', move);
  list.addEventListener('pointerup', () => drop(true));
  list.addEventListener('pointercancel', () => drop(true));
  list.addEventListener('keydown', (e) => {
    const grip = e.target.closest('.grip');
    if (!grip || !['ArrowUp', 'ArrowDown'].includes(e.key)) return;
    e.preventDefault();
    const one = grip.closest('.mover');
    const other = e.key === 'ArrowUp' ? one.previousElementSibling : one.nextElementSibling;
    if (!other) return;
    if (e.key === 'ArrowUp') other.before(one);
    else other.after(one);
    grip.focus();
    done();
  });
}
