package main

import (
    "crypto/tls"
    "fmt"
    "log"
    "net/smtp"
    "os"
    "strings"
    "time"

    "gorm.io/gorm"
)

func smtpConfigured() bool {
    return os.Getenv("SMTP_HOST") != "" && os.Getenv("SMTP_USER") != "" && os.Getenv("SMTP_PASS") != ""
}

func sendEmail(to []string, subject, body string) error {
    host := os.Getenv("SMTP_HOST")
    port := os.Getenv("SMTP_PORT")
    if port == "" { port = "587" }
    user := os.Getenv("SMTP_USER")
    pass := os.Getenv("SMTP_PASS")
    from := os.Getenv("SMTP_FROM")
    if from == "" { from = user }
    addr := host + ":" + port
    header := "From: " + from + "\r\n" +
        "To: " + strings.Join(to, ",") + "\r\n" +
        "Subject: " + subject + "\r\n" +
        "MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n"
    msg := []byte(header + body)

    // TLS if possible
    c, err := smtp.Dial(addr)
    if err != nil { return err }
    defer c.Close()
    if ok, _ := c.Extension("STARTTLS"); ok {
        tlsconfig := &tls.Config{ServerName: host}
        if err = c.StartTLS(tlsconfig); err != nil { return err }
    }
    if ok, _ := c.Extension("AUTH"); ok {
        auth := smtp.PlainAuth("", user, pass, host)
        if err = c.Auth(auth); err != nil { return err }
    }
    if err = c.Mail(from); err != nil { return err }
    for _, rcpt := range to { if err = c.Rcpt(rcpt); err != nil { return err } }
    w, err := c.Data(); if err != nil { return err }
    if _, err = w.Write(msg); err != nil { return err }
    if err = w.Close(); err != nil { return err }
    return c.Quit()
}

// Build reminder emails per pastor
func BuildFollowupReminders(db *gorm.DB, absentDays int) map[uint][]Member {
    cutoff := time.Now().AddDate(0,0,-absentDays)
    var items []Member
    db.Preload("AssignedPastor").Where("active = ? AND (last_seen IS NULL OR last_seen < ?)", true, cutoff).Find(&items)
    m := map[uint][]Member{}
    for _, x := range items {
        if x.AssignedPastorID != nil { m[*x.AssignedPastorID] = append(m[*x.AssignedPastorID], x) }
    }
    return m
}

func SendFollowupReminders(db *gorm.DB, absentDays int) error {
    if !smtpConfigured() { log.Printf("SMTP not configured; skipping email send"); return nil }
    groups := BuildFollowupReminders(db, absentDays)
    for pid, list := range groups {
        var p User
        if err := db.First(&p, pid).Error; err != nil || p.Email == nil || *p.Email == "" { continue }
        lines := []string{"Dear Pastor, here are members absent for the last weeks:", ""}
        for _, m := range list {
            last := "never"
            if m.LastSeen != nil { last = m.LastSeen.Format("2006-01-02") }
            lines = append(lines, fmt.Sprintf("- %s %s (%s, %s) last seen: %s", m.FirstName, m.LastName, or(m.Phone, "-"), or(m.Area, "-"), last))
        }
        body := strings.Join(lines, "\n") + "\n\nGod bless you."
        _ = sendEmail([]string{*p.Email}, "Follow-up reminders", body)
    }
    return nil
}

func WeeklyDigest(db *gorm.DB) (string, error) {
    var members int64
    db.Model(&Member{}).Count(&members)
    // attendance last service
    var lastDate struct{ Date time.Time }
    db.Model(&Attendance{}).Select("MAX(date) as date").Scan(&lastDate)
    var headcount int64
    if !lastDate.Date.IsZero() { db.Model(&Attendance{}).Where("date = ?", lastDate.Date).Count(&headcount) }
    // absentees
    cutoff := time.Now().AddDate(0,0,-21)
    var abs int64
    db.Model(&Member{}).Where("active = ? AND (last_seen IS NULL OR last_seen < ?)", true, cutoff).Count(&abs)
    return fmt.Sprintf("Members: %d\nLast service headcount: %d\nAbsentees (21+ days): %d\n", members, headcount, abs), nil
}

func or[T ~string](ptr *T, def string) string { if ptr == nil || *ptr == "" { return def }; return string(*ptr) }

