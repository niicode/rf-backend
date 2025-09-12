package main

import (
    "log"
    "os"
    "time"

    "gorm.io/gorm"
)

func StartSchedulers(db *gorm.DB) {
    // Run a catch-up for today shortly after start
    go func() {
        // slight delay to allow server to fully start
        time.Sleep(3 * time.Second)
        if err := sendBirthdayBatch(db); err != nil { log.Printf("birthday batch (startup) error: %v", err) }
        for {
            // sleep until next local midnight
            now := time.Now()
            next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
            time.Sleep(time.Until(next))
            if err := sendBirthdayBatch(db); err != nil { log.Printf("birthday batch error: %v", err) }
        }
    }()
}

func sendBirthdayBatch(db *gorm.DB) error {
    today := time.Now()
    ms := membersWithBirthdayToday(db, today)
    if len(ms) == 0 { return nil }
    tmpl := os.Getenv("BIRTHDAY_SMS_TEMPLATE")
    if tmpl == "" {
        tmpl = "Happy Birthday {firstName}! We celebrate you at Redemption Fire Tabernacle International. May God richly bless you. – REFTI"
    }
    notifyPastor := getenvBool("BIRTHDAY_NOTIFY_PASTOR", false)
    ptmpl := os.Getenv("BIRTHDAY_PASTOR_TEMPLATE")
    if ptmpl == "" { ptmpl = "Today is {fullName}'s birthday. Kindly reach out and celebrate them." }

    for _, m := range ms {
        nums := collectMemberNumbers(db, []uint{m.ID})
        if len(nums) > 0 {
            msg := personalizeMemberMessage(db, m, tmpl)
            _ = sendSMSViaMnotify(nums, msg)
        }
        if notifyPastor && m.AssignedPastorID != nil {
            var u User
            if err := db.First(&u, *m.AssignedPastorID).Error; err == nil && u.Phone != nil && *u.Phone != "" {
                if f, ok := formatGH(*u.Phone); ok {
                    msg := personalizeMemberMessage(db, m, ptmpl)
                    _ = sendSMSViaMnotify([]string{f}, msg)
                }
            }
        }
    }
    return nil
}

func membersWithBirthdayToday(db *gorm.DB, day time.Time) []Member {
    var ms []Member
    month := int(day.Month())
    dom := day.Day()
    // PostgreSQL-specific EXTRACT for month/day
    db.Where("birthday IS NOT NULL AND EXTRACT(MONTH FROM birthday) = ? AND EXTRACT(DAY FROM birthday) = ?", month, dom).Find(&ms)
    return ms
}

func getenvBool(k string, def bool) bool {
    v := os.Getenv(k)
    if v == "" { return def }
    switch v {
    case "1", "t", "T", "true", "TRUE", "True", "yes", "Y", "y":
        return true
    }
    return false
}

