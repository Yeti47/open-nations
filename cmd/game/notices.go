package main

import (
	"log"

	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/ui"
)

// menuNotice shows one of the port's own notices (internal/i18n) on a menu,
// in the language of the current install, and logs its cause in English.
// Notices the original has text for use DV.tdb instead.
func (a *app) menuNotice(st *ui.MenuState, key i18n.Key, cause error) {
	if cause != nil {
		log.Printf("game: %s: %v", i18n.Text(i18n.Fallback, key), cause)
	}
	if st != nil {
		st.Notice = i18n.Text(a.ui.TextLang(), key)
	}
}
