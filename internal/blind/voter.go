package blind

import (
	"encoding/json"
	"errors"

	"automagik.si/lmark/internal/scrub"
)

// VoterText admits only the exact inert briefing carried in the voter view.
// A needed line with identity evidence must be withheld, since masking changes
// the brief. No media is cleared by this receipt.
func VoterText(value any, dictionary scrub.Dictionary, scanner string) (scrub.Report, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return scrub.Report{}, err
	}
	report := scrub.ScanJudgeText(dictionary, scanner, body, nil)
	if !scrub.ClearedJudgeReport(report, scanner, scrub.JudgeDictionaryPin(dictionary)) {
		return report, errors.New("voter brief failed the private text scan")
	}
	return report, nil
}

// VoterHandle creates a fresh opaque side handle using the blind package
// convention.
func VoterHandle(dictionary scrub.Dictionary) (string, error) {
	return newHandle(dictionary)
}
