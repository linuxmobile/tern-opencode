package ui

// welcomeLogoSVG is the prompt-mark logo shown on the welcome card.
const welcomeLogoSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="60" height="50" viewBox="0 0 60 50">` +
	`<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">` +
	`<stop offset="0" stop-color="#4f8cff"/><stop offset="1" stop-color="#b06cff"/>` +
	`</linearGradient></defs>` +
	`<rect x="3" y="2.5" width="54" height="45" rx="12" fill="url(#g)"/>` +
	`<path d="M18 17 L28 25 L18 33" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>` +
	`<rect x="32" y="31" width="14" height="4" rx="2" fill="#fff"/>` +
	`</svg>`

// installLogo sends the welcome logo to Tern once and keeps its blob id.
func (a *App) installLogo() {
	if a.sess == nil {
		return
	}
	id, err := a.sess.Blob([]byte(welcomeLogoSVG), "image/svg+xml")
	if err != nil {
		debugf("logo: blob error: %v", err)
		return
	}
	a.mu.Lock()
	a.logoBlob = id
	a.mu.Unlock()
}
