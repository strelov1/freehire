import { BOARD_COLUMNS, type BoardColumnId } from '#lib/board.js';

// The column whose left edge is nearest the row's own, i.e. the one at the start of the view.
export function nearestColumn(row: HTMLElement): BoardColumnId | undefined {
  const left = row.getBoundingClientRect().left;
  let nearest = Infinity;
  let found: BoardColumnId | undefined;
  for (const [index, column] of BOARD_COLUMNS.entries()) {
    const section = row.children[index];
    if (!section) continue;
    const distance = Math.abs(section.getBoundingClientRect().left - left);
    if (distance < nearest) {
      nearest = distance;
      found = column.id;
    }
  }
  return found;
}

// Scrolls the row so the column starts at its left edge; false when there is no such column.
export function scrollToColumn(row: HTMLElement, id: string): boolean {
  const section = row.children[BOARD_COLUMNS.findIndex((col) => col.id === id)];
  if (!section) return false;
  row.scrollLeft += section.getBoundingClientRect().left - row.getBoundingClientRect().left;
  return true;
}
