package soundprefs

// Spoken announcements of other participants entering, leaving, stepping
// away and coming back in the local channel. The phrases are prerecorded clips in internal/voiceprompts.
const (
	AnnounceVoiceFemale = "female"
	AnnounceVoiceMale   = "male"

	AnnounceLanguageRussian = "ru"
	AnnounceLanguageEnglish = "en"
	AnnounceLanguageKyrgyz  = "ky"

	DefaultAnnounceVoice    = AnnounceVoiceFemale
	DefaultAnnounceLanguage = AnnounceLanguageRussian
	DefaultAnnounceVolume   = float32(0.5)
)

// Announcements are the spoken join, leave, away and return settings of one client.
type Announcements struct {
	Join     bool
	Leave    bool
	Away     bool
	Returned bool
	Volume   float32
	Voice    string
	Language string
}

// DefaultAnnouncements speaks joins and leaves in a female Russian voice;
// away and return keep their tone cues until the user turns them on.
func DefaultAnnouncements() Announcements {
	return Announcements{
		Join: true, Leave: true, Away: false, Returned: false, Volume: DefaultAnnounceVolume,
		Voice: DefaultAnnounceVoice, Language: DefaultAnnounceLanguage,
	}
}

// NormalizeAnnounceVoice reports whether value is a known voice.
func NormalizeAnnounceVoice(value string) (string, bool) {
	switch value {
	case AnnounceVoiceFemale, AnnounceVoiceMale:
		return value, true
	default:
		return DefaultAnnounceVoice, false
	}
}

// NormalizeAnnounceLanguage reports whether value is a language with phrases.
func NormalizeAnnounceLanguage(value string) (string, bool) {
	switch value {
	case AnnounceLanguageRussian, AnnounceLanguageEnglish, AnnounceLanguageKyrgyz:
		return value, true
	default:
		return DefaultAnnounceLanguage, false
	}
}
