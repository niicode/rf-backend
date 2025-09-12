package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"gorm.io/gorm"
)

type smsPayload struct {
	Recipient    []string `json:"recipient"`
	Message      string   `json:"message"`
	Sender       string   `json:"sender"`
	IsSchedule   string   `json:"is_schedule,omitempty"`
	ScheduleDate string   `json:"schedule_date,omitempty"`
}

// Send SMS via mNotify quick endpoint. See: https://api.mnotify.com/api/sms/quick?key=API_KEY
func sendSMSViaMnotify(numbers []string, message string) error {
	apiKey := os.Getenv("MNOTIFY_API_KEY")
	fmt.Println("MNOTIFY_API_KEY:", apiKey)
	if apiKey == "" {
		// Development mode: log SMS instead of sending
		fmt.Printf("[SMS MOCK] Would send SMS to %v: %s\n", numbers, message)
		return nil
	}
	sender := os.Getenv("MNOTIFY_SENDER_ID")
	if sender == "" {
		sender = "REFTI"
	}
	payload := smsPayload{Recipient: numbers, Message: message, Sender: sender, IsSchedule: "false", ScheduleDate: ""}
	b, _ := json.Marshal(payload)
	url := fmt.Sprintf("https://api.mnotify.com/api/sms/quick?key=%s", apiKey)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("mnotify status: %s", resp.Status)
	}
	return nil
}

// format Ghana numbers to international format without '+' e.g., 23324xxxxxxx
func formatGH(num string) (string, bool) {
	// Normalize: keep digits only
	n := strings.TrimSpace(num)
	if n == "" {
		return "", false
	}
	b := make([]rune, 0, len(n))
	for _, ch := range n {
		if ch >= '0' && ch <= '9' {
			b = append(b, ch)
		}
	}
	digits := string(b)
	if digits == "" {
		return "", false
	}
	// Handle international prefixes like +233 or 00233
	if strings.HasPrefix(digits, "00") {
		digits = digits[2:]
	}
	if strings.HasPrefix(digits, "2330") && len(digits) == 13 {
		// Some store 2330XXXXXXXXX; convert to 233XXXXXXXXX
		return "233" + digits[4:], true
	}
	if strings.HasPrefix(digits, "233") && len(digits) == 12 {
		return digits, true
	}
	if strings.HasPrefix(digits, "0") && len(digits) == 10 {
		return "233" + digits[1:], true
	}
	if len(digits) == 9 {
		return "233" + digits, true
	}
	// Unknown pattern; reject so we don't send bad numbers
	return "", false
}

func collectMemberNumbers(db *gorm.DB, ids []uint) []string {
	if len(ids) == 0 {
		return nil
	}
	var ms []Member
	db.Where("id IN ?", ids).Find(&ms)
	set := map[string]struct{}{}
	out := []string{}
	for _, m := range ms {
		if m.Phone != nil && *m.Phone != "" {
			if f, ok := formatGH(*m.Phone); ok {
				if _, seen := set[f]; !seen {
					set[f] = struct{}{}
					out = append(out, f)
				}
			}
		}
		if m.AltPhone != nil && *m.AltPhone != "" {
			if f, ok := formatGH(*m.AltPhone); ok {
				if _, seen := set[f]; !seen {
					set[f] = struct{}{}
					out = append(out, f)
				}
			}
		}
	}
	return out
}

func collectPastorNumbers(db *gorm.DB) []string {
	var users []User
	db.Where("role = ? AND phone IS NOT NULL", "pastor").Find(&users)
	set := map[string]struct{}{}
	out := []string{}
	for _, u := range users {
		if u.Phone != nil && *u.Phone != "" {
			if f, ok := formatGH(*u.Phone); ok {
				if _, seen := set[f]; !seen {
					set[f] = struct{}{}
					out = append(out, f)
				}
			}
		}
	}
	return out
}

func personalizeMemberMessage(db *gorm.DB, m Member, tmpl string) string {
	msg := tmpl
	full := strings.TrimSpace(m.FirstName + " " + m.LastName)
	msg = strings.ReplaceAll(msg, "{firstName}", m.FirstName)
	msg = strings.ReplaceAll(msg, "{lastName}", m.LastName)
	msg = strings.ReplaceAll(msg, "{fullName}", full)
	// Portal login URL placeholder
	portalURL := getenv("PORTAL_LOGIN_URL", "")
	msg = strings.ReplaceAll(msg, "{portalUrl}", portalURL)
	if m.Ministry == nil && m.MinistryID != nil {
		var mi Ministry
		_ = db.First(&mi, *m.MinistryID).Error
		m.Ministry = &mi
	}
	if m.Ministry != nil {
		msg = strings.ReplaceAll(msg, "{ministry}", m.Ministry.Name)
	}
	if m.AssignedPastor == nil && m.AssignedPastorID != nil {
		var p User
		_ = db.First(&p, *m.AssignedPastorID).Error
		m.AssignedPastor = &p
	}
	if m.AssignedPastor != nil {
		msg = strings.ReplaceAll(msg, "{pastor}", m.AssignedPastor.Username)
	}
	return msg
}

func personalizePastorMessage(u User, tmpl string) string {
	msg := tmpl
	name := u.Username
	msg = strings.ReplaceAll(msg, "{username}", name)
	msg = strings.ReplaceAll(msg, "{pastor}", name)
	// Portal login URL placeholder (in case templates reference it)
	portalURL := getenv("PORTAL_LOGIN_URL", "")
	msg = strings.ReplaceAll(msg, "{portalUrl}", portalURL)
	return msg
}
