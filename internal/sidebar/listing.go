// Package sidebar contains the panels beside the assembly listing.
package sidebar

import (
	"loov.dev/lensm/internal/codeview"
	"loov.dev/lensm/internal/gui"
	"loov.dev/lensm/internal/pprof"
)

type Listing struct {
	Theme     *gui.Theme
	Code      *codeview.UI
	Profile   *pprof.Profile
	Comparing bool
	Reveal    func(first, last int)
}
