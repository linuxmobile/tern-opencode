package ui

// surfaceCSS is the scoped stylesheet sent to the surface at open. TSP
// sheets are confined to this surface by Tern.
const surfaceCSS = `
[data-role='topencode.welcome'] { padding: 12px; }
[data-role='topencode.notice'] { opacity: 0.72; }
[data-role='topencode.child.head'] { padding: 4px 0; }
[data-role='topencode.editor'] .sf-editor { border-bottom-left-radius: 0px; border-bottom-right-radius: 0px; border-bottom: none; }
[data-role='topencode.composer.bar'] { background: var(--well); border-radius: 0px 0px 12px 12px; padding: 3px 6px 5px; margin-top: -1px; }
[data-role='topencode.composer.context'] { color: var(--ink3); }
`
