package portal

import (
	"errors"
	"regexp"
	"strings"

	"github.com/CharitonMedia/togavsu-client-portal/internal/coreapi"
)

var (
	accountE164    = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
	accountUSPhone = regexp.MustCompile(`^1?([2-9][0-9]{2}[2-9][0-9]{6})$`)
	// The firm profile exposes a free-text mailing address, not a country field.
	// Only infer US from an explicit country suffix or a US state and ZIP suffix.
	accountUSAddress = regexp.MustCompile(`(?i)(\b(US|USA|U\.S\.|U\.S\.A\.|United States( of America)?)|\b(AL|AK|AZ|AR|CA|CO|CT|DE|DC|FL|GA|HI|ID|IL|IN|IA|KS|KY|LA|ME|MD|MA|MI|MN|MS|MO|MT|NE|NV|NH|NJ|NM|NY|NC|ND|OH|OK|OR|PA|RI|SC|SD|TN|TX|UT|VT|VA|WA|WV|WI|WY)\s+\d{5}(-\d{4})?)\s*$`)
)

func accountPhone(phone string, firm FirmProfile) (string, error) {
	if phone == "" {
		return "", nil
	}
	compact := strings.Map(func(r rune) rune {
		if strings.ContainsRune(" ()-.", r) {
			return -rune(one)
		}
		return r
	}, phone)
	if accountE164.MatchString(compact) {
		return compact, nil
	}
	if accountUSAddress.MatchString(firm.Address) {
		if match := accountUSPhone.FindStringSubmatch(compact); match != nil {
			return "+1" + match[one], nil
		}
	}
	return "", badRequest("Phone: enter a number with area and country code, such as +12025550105.")
}

func accountError(err error, clearingPhone bool) string {
	var local *apiError
	if errors.As(err, &local) {
		return local.Message
	}
	var core *coreapi.Error
	if !errors.As(err, &core) {
		return "Contact details could not be saved. Please try again."
	}
	field := core.Field
	if field == "" {
		field = core.Detail // older problem replies use detail for the field
	}
	if field == "phone" && clearingPhone {
		return "Phone: this server cannot remove a saved phone number yet. The phone was not removed."
	}
	labels := map[string]string{
		"email": "Email", "phone": "Phone", "address.line1": "Address", "address.line2": "Address line 2",
		"address.city": "City", "address.region": "State", "address.postal_code": "ZIP", "address.country": "Country",
		"address": "Address",
	}
	if label, ok := labels[field]; ok {
		return label + ": check this field and try again."
	}
	if field != "" {
		return "Contact field “" + field + "”: check this field and try again."
	}
	return "Contact details could not be saved. Please try again."
}
