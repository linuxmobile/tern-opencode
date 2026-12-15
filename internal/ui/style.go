package ui

// surfaceCSS is the scoped stylesheet sent to the surface at open. TSP
// sheets are confined to this surface by Tern.
const surfaceCSS = `
[data-role='topencode.notice'] { opacity: 0.72; }
.sf-menu-pop { background-color: light-dark(#ffffff, #232327); z-index: 100; }
[data-role='topencode.child.head'] { padding: 4px 0; }
.sf-row[data-role='omp.composer.bar'] { align-items: center; }
.sf-row[data-role='omp.composer.bar'] .sf-button { flex-shrink: 1; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-menu-trigger { display: inline-flex; align-items: center; gap: 2px; flex-shrink: 1; min-width: 0; white-space: nowrap; }
.sf-row[data-role='omp.composer.bar'] .sf-menu-anchor { align-self: center !important; }
.sf-row[data-role='omp.composer.bar'] .sf-menu-caret { position: static; margin: 0; align-self: center; }
.sf-row[data-role='omp.composer.bar'] .sf-btn-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sf-place { display: none !important; }
.sf-caption { display: none !important; }
.sf-row[data-role='omp.composer.bar'] [data-role='omp.composer.working'] { order: 9; }
.sf-row[data-role='omp.composer.bar'] [data-role='topencode.composer.send'] { flex-shrink: 0; order: 10; }

`
