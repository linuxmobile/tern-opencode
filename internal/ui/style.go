package ui

// surfaceCSS is the scoped stylesheet sent to the surface at open. TSP
// sheets are confined to this surface by Tern.
const surfaceCSS = `
[data-role='topencode.notice'] { opacity: 0.72; }
[data-role='topencode.child.head'] { padding: 4px 0; }
.sf-row[data-role='omp.composer.bar'] { align-items: center; }
.sf-row[data-role='omp.composer.bar'] .sf-select { align-self: center; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-select-btn { min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-select-v { overflow: hidden; text-overflow: ellipsis; }
.sf-place { align-self: center; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] [data-role='omp.composer.working'] { order: 9; }
.sf-row[data-role='omp.composer.bar'] [data-role='topencode.composer.send'] { order: 10; }
[data-role='topencode.model.rail'] { min-width: 150px; padding-right: 8px; }
[data-role='topencode.model.rail'] { position: sticky; top: 0; align-self: flex-start; }
`
