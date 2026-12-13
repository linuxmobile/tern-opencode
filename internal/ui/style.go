package ui

// surfaceCSS is the scoped stylesheet sent to the surface at open. TSP
// sheets are confined to this surface by Tern.
const surfaceCSS = `
[data-role='topencode.notice'] { opacity: 0.72; }
[data-role='topencode.child.head'] { padding: 4px 0; }
.sf-editor > .sf-in-end { margin: 0 4px 4px 0; }
.sf-row[data-role='omp.composer.bar'] { align-items: center; }
.sf-row[data-role='omp.composer.bar'] .sf-select { align-self: center; min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-select-btn { min-width: 0; }
.sf-row[data-role='omp.composer.bar'] .sf-select-v { overflow: hidden; text-overflow: ellipsis; }
.sf-place { align-self: center; min-width: 0; }
`
