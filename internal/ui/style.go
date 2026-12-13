package ui

// surfaceCSS is the scoped stylesheet sent to the surface at open. TSP
// sheets are confined to this surface by Tern.
const surfaceCSS = `
[data-role='topencode.welcome'] { padding: 12px; }
[data-role='topencode.notice'] { opacity: 0.72; }
[data-role='topencode.child.head'] { padding: 4px 0; }
[data-role='topencode.composer.bar'] { padding-top: 2px; }
[data-role='topencode.composer.context'] { color: var(--ink3); }
`
