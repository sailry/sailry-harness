package hostui

import (
	"bytes"
	"image/color"
	"image/png"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/identity"
)

var (
	onlineDotSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16">
  <circle cx="8" cy="8" r="6.5" fill="#22C55E" fill-opacity="0.22"/>
  <circle cx="8" cy="8" r="4.2" fill="#22C55E"/>
  <circle cx="6.6" cy="6.6" r="1.2" fill="#DCFCE7" fill-opacity="0.85"/>
</svg>`))

	offlineDotSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16">
  <circle cx="8" cy="8" r="5.5" fill="#94A3B8" fill-opacity="0.18" stroke="#94A3B8" stroke-width="1.4"/>
  <circle cx="8" cy="8" r="2.6" fill="#94A3B8"/>
</svg>`))

	permHeroPendingSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="76" height="76" viewBox="0 0 76 76">
  <defs>
    <linearGradient id="shieldGrad" x1="14" y1="10" x2="62" y2="66" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#3B82F6"/>
      <stop offset="100%" stop-color="#2563EB"/>
    </linearGradient>
  </defs>
  <circle cx="38" cy="38" r="35" fill="#3B82F6" fill-opacity="0.10" stroke="#3B82F6" stroke-opacity="0.28" stroke-width="1.5"/>
  <circle cx="38" cy="38" r="27" fill="#3B82F6" fill-opacity="0.08" stroke="#60A5FA" stroke-opacity="0.25" stroke-dasharray="4 4" stroke-width="1.2"/>
  <path d="M38 15L56 22.5V36.8C56 49.2 48.3 58.6 38 62.5C27.7 58.6 20 49.2 20 36.8V22.5L38 15Z" fill="url(#shieldGrad)"/>
  <path d="M38 18.5L52.5 24.6V36.6C52.5 46.9 46.3 54.8 38 58.3" fill="none" stroke="#93C5FD" stroke-opacity="0.55" stroke-width="1.4" stroke-linecap="round"/>
  <rect x="31" y="35" width="14" height="11" rx="3" fill="#FFFFFF"/>
  <path d="M34 35V31.5C34 29.3 35.8 27.5 38 27.5C40.2 27.5 42 29.3 42 31.5V35" fill="none" stroke="#FFFFFF" stroke-width="2.6" stroke-linecap="round"/>
  <circle cx="57" cy="20" r="6" fill="#F59E0B"/>
  <circle cx="57" cy="20" r="2.4" fill="#FEF3C7"/>
</svg>`))

	permHeroReadySVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="76" height="76" viewBox="0 0 76 76">
  <defs>
    <linearGradient id="readyGrad" x1="14" y1="10" x2="62" y2="66" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#22C55E"/>
      <stop offset="100%" stop-color="#16A34A"/>
    </linearGradient>
  </defs>
  <circle cx="38" cy="38" r="35" fill="#22C55E" fill-opacity="0.12" stroke="#22C55E" stroke-opacity="0.34" stroke-width="1.5"/>
  <circle cx="38" cy="38" r="27" fill="#22C55E" fill-opacity="0.09"/>
  <path d="M38 15L56 22.5V36.8C56 49.2 48.3 58.6 38 62.5C27.7 58.6 20 49.2 20 36.8V22.5L38 15Z" fill="url(#readyGrad)"/>
  <path d="M30.5 38.5L35.8 43.8L46.5 32.5" fill="none" stroke="#FFFFFF" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round"/>
  <circle cx="58" cy="20" r="4.5" fill="#4ADE80"/>
  <circle cx="19" cy="24" r="3" fill="#86EFAC"/>
</svg>`))

	permStepClickSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40">
  <rect x="4" y="7" width="32" height="24" rx="6" fill="#3B82F6" fill-opacity="0.14" stroke="#3B82F6" stroke-width="1.8"/>
  <line x1="13" y1="7" x2="13" y2="31" stroke="#3B82F6" stroke-opacity="0.45" stroke-width="1.5"/>
  <rect x="17" y="14" width="14" height="5" rx="2.5" fill="#3B82F6"/>
  <path d="M25 22L31 25.5L27.8 27.2L29.5 31L27.2 32L25.5 28.2L23.5 30.5Z" fill="#2563EB"/>
</svg>`))

	permStepToggleSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40">
  <rect x="5" y="12" width="30" height="16" rx="8" fill="#F59E0B" fill-opacity="0.18" stroke="#F59E0B" stroke-width="1.8"/>
  <circle cx="27" cy="20" r="5.5" fill="#F59E0B"/>
  <path d="M11 20H17" stroke="#F59E0B" stroke-width="2" stroke-linecap="round"/>
</svg>`))

	permStepLiveSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40">
  <circle cx="20" cy="20" r="14" fill="#22C55E" fill-opacity="0.16" stroke="#22C55E" stroke-width="1.8"/>
  <path d="M14 20.4L18.2 24.6L26.5 15.8" fill="none" stroke="#22C55E" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`))

	permDiskTileSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="36" height="36" viewBox="0 0 36 36">
  <rect x="5" y="7" width="26" height="22" rx="5" fill="#3B82F6" fill-opacity="0.16" stroke="#3B82F6" stroke-width="2"/>
  <line x1="5" y1="21" x2="31" y2="21" stroke="#3B82F6" stroke-width="1.8"/>
  <circle cx="10.5" cy="25" r="1.7" fill="#3B82F6"/>
  <circle cx="15.5" cy="25" r="1.7" fill="#60A5FA"/>
  <path d="M13 14H23" stroke="#3B82F6" stroke-width="2" stroke-linecap="round"/>
</svg>`))

	permAccessTileSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="36" height="36" viewBox="0 0 36 36">
  <rect x="5" y="6" width="26" height="20" rx="4.5" fill="#8B5CF6" fill-opacity="0.16" stroke="#8B5CF6" stroke-width="2"/>
  <circle cx="10" cy="11" r="1.3" fill="#8B5CF6"/>
  <circle cx="14" cy="11" r="1.3" fill="#A78BFA"/>
  <path d="M18 15L27 19.5L22.5 21.6L24.6 26.8L21.8 28L19.7 22.8L16.8 25.5Z" fill="#8B5CF6"/>
</svg>`))

	permScreenTileSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="36" height="36" viewBox="0 0 36 36">
  <rect x="4.5" y="7" width="27" height="19" rx="4.5" fill="#0EA5E9" fill-opacity="0.16" stroke="#0EA5E9" stroke-width="2"/>
  <circle cx="18" cy="16.5" r="4.5" fill="none" stroke="#0EA5E9" stroke-width="2"/>
  <circle cx="25.5" cy="11.5" r="1.6" fill="#EF4444"/>
  <path d="M13 30H23" stroke="#0EA5E9" stroke-width="2.2" stroke-linecap="round"/>
</svg>`))

	shareHeroSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="72" height="72" viewBox="0 0 72 72">
  <defs>
    <linearGradient id="shareGrad" x1="10" y1="10" x2="62" y2="62" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#2563EB"/>
      <stop offset="100%" stop-color="#0EA5E9"/>
    </linearGradient>
  </defs>
  <circle cx="36" cy="36" r="33" fill="#2563EB" fill-opacity="0.10" stroke="#3B82F6" stroke-opacity="0.30" stroke-width="1.5"/>
  <rect x="13" y="24" width="17" height="22" rx="4" fill="url(#shareGrad)"/>
  <rect x="42" y="24" width="17" height="22" rx="4" fill="url(#shareGrad)"/>
  <path d="M30 32H42" stroke="#3B82F6" stroke-width="2.4" stroke-linecap="round" stroke-dasharray="3 3"/>
  <path d="M30 39H42" stroke="#22C55E" stroke-width="2.4" stroke-linecap="round"/>
  <circle cx="21.5" cy="31" r="2" fill="#FFFFFF"/>
  <circle cx="50.5" cy="31" r="2" fill="#FFFFFF"/>
  <path d="M18 39H25" stroke="#BFDBFE" stroke-width="2" stroke-linecap="round"/>
  <path d="M47 39H54" stroke="#BFDBFE" stroke-width="2" stroke-linecap="round"/>
  <circle cx="36" cy="39" r="3.5" fill="#22C55E"/>
</svg>`))
)

var (
	statusIconsOnce sync.Once
	onlineMenuDot   *mygo.MenuIcon
	offlineMenuDot  *mygo.MenuIcon
)

func statusMenuIcon(online bool) *mygo.MenuIcon {
	statusIconsOnce.Do(func() {
		onlineMenuDot, _ = mygo.NewMenuIconSVG(onlineDotSVG, false)
		offlineMenuDot, _ = mygo.NewMenuIconSVG(offlineDotSVG, false)
	})
	if online {
		return onlineMenuDot
	}
	return offlineMenuDot
}

// TrayIconPNG renders a crisp native tray icon PNG and reports whether macOS
// should treat it as a monochrome menu-bar template image.
func TrayIconPNG(product identity.Desktop, goos string) ([]byte, bool, error) {
	if goos == "darwin" {
		rgba := icons.SailryMark.Image(44, 44, color.Black)
		var buf bytes.Buffer
		if err := png.Encode(&buf, rgba); err != nil {
			return nil, false, err
		}
		return buf.Bytes(), true, nil
	}
	logo := icons.Logo(product.WelcomeLogo)
	rgba := logo.Image(64, 64, color.White)
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return nil, false, err
	}
	return buf.Bytes(), false, nil
}
