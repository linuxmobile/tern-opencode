package ui

// surfaceCSS is the scoped stylesheet sent to the surface at open. TSP
// sheets are confined to this surface by Tern.
const surfaceCSS = `
[data-role='topencode.notice'] { opacity: 0.72; }
.sf-menu-pop { background-color: light-dark(#ffffff, #232327); }
[data-role='topencode.child.head'] { padding: 4px 0; }
.sf-row[data-role='omp.composer.bar'] { align-items: center; }
.sf-row[data-role='omp.composer.bar'] .sf-button { flex-shrink: 1; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-menu-trigger { flex-shrink: 1; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-btn-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sf-row[data-role='omp.composer.bar'] .sf-place { align-self: center; flex-shrink: 1; min-width: 0; order: 8; }
.sf-row[data-role='omp.composer.bar'] .sf-place-dir { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.sf-row[data-role='omp.composer.bar'] .sf-place-leaf { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.sf-row[data-role='omp.composer.bar'] [data-role='omp.composer.working'] { order: 9; }
.sf-row[data-role='omp.composer.bar'] [data-role='topencode.composer.send'] { order: 10; }

`
