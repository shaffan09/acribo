package settings

// States of the tour.
const (
	// TourPending is set when Acribo is started for the first time. It is empty if Acribo has
	// been used before the tour was added.
	TourPending = "pending"
	TourDone    = "done"
)

// OnboardingSettings remember what has been shown at the start.
type OnboardingSettings struct {
	baseModel

	Tour string `key:"tour" json:"tour"`
	// HarperOffered is "true" after the user was asked to install the grammar checker.
	HarperOffered string `key:"harperOffered" json:"harperOffered"`
}

func (o *OnboardingSettings) Load() error     { return o.load(o, nil) }
func (o *OnboardingSettings) Save() error     { return o.save(o) }
func (o *OnboardingSettings) Validate() error { return nil }
