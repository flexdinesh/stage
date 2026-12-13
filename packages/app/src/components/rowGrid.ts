/**
 * Laptop columns shared by task and tree rows (from 768px): the title block, the state column (a task's chip, a
 * tree's bar and counts) and the action column. Both kinds start their title at the row edge and carry their state in
 * the same column, so a mixed list keeps one axis. Phone grids stay each row's own.
 */
export const ROW_STATE_COLUMNS = "md:grid-cols-[minmax(0,1fr)_200px_152px] md:gap-x-5 lg:grid-cols-[minmax(0,1fr)_240px_176px]";
