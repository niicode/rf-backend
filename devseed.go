package main

import (
    crand "crypto/rand"
    "fmt"
    "math/rand"
    "strings"
    "time"

    "github.com/gin-gonic/gin"
    "golang.org/x/crypto/bcrypt"
    "gorm.io/gorm"
)

func DevSeedHandler(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        // size parameters
        membersN := parseIntDefault(c.Query("members"), 150)
        months := parseIntDefault(c.Query("months"), 12)

        if err := seedDemo(db, membersN, months); err != nil {
            c.JSON(500, gin.H{"error": err.Error()})
            return
        }
        c.JSON(200, gin.H{"ok": true, "members": membersN, "months": months})
    }
}

// Dev-only: clear all members and related attendance/visits, and unlink references
func DevClearMembersHandler(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        // unlink ministry heads
        db.Model(&Ministry{}).Where("head_member_id IS NOT NULL").Update("head_member_id", nil)
        // unlink transactions
        db.Model(&Transaction{}).Where("member_id IS NOT NULL").Update("member_id", nil)
        // delete attendance and visits first (to avoid FKs in some setups)
        db.Where("1 = 1").Delete(&Attendance{})
        db.Where("1 = 1").Delete(&VisitAssignment{})
        // delete members
        db.Where("1 = 1").Delete(&Member{})
        c.Status(204)
    }
}

// Dev-only: reset all demo data (keep users by default). Optional reseed after reset.
// Query params:
// - reseed=1 to seed after clearing
// - members (int), months (int) for seeding sizes
// - wipeUsers=1 to delete all non-superadmin users
func DevResetAllHandler(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        // unlink relations
        db.Model(&Ministry{}).Where("head_member_id IS NOT NULL").Update("head_member_id", nil)
        db.Model(&Transaction{}).Where("member_id IS NOT NULL").Update("member_id", nil)

        // delete dependent entities
        db.Where("1 = 1").Delete(&Attendance{})
        db.Where("1 = 1").Delete(&VisitAssignment{})
        db.Where("1 = 1").Delete(&Expense{})
        db.Where("1 = 1").Delete(&FundRequest{})
        db.Where("1 = 1").Delete(&Transaction{})
        db.Where("1 = 1").Delete(&Event{})
        db.Where("1 = 1").Delete(&Theme{})
        db.Where("1 = 1").Delete(&Config{})
        db.Where("1 = 1").Delete(&Project{})
        db.Where("1 = 1").Delete(&Member{})
        db.Where("1 = 1").Delete(&Ministry{})

        // optionally wipe users except superadmin
        if c.Query("wipeUsers") == "1" {
            db.Where("role <> ?", "superadmin").Delete(&User{})
        }

        // re-seed base ministries and superuser if missing
        _ = SeedInitial(db)

        reseed := c.Query("reseed") == "1"
        if reseed {
            membersN := parseIntDefault(c.Query("members"), 150)
            months := parseIntDefault(c.Query("months"), 12)
            if err := seedDemo(db, membersN, months); err != nil {
                c.JSON(500, gin.H{"error": err.Error()}); return
            }
            c.JSON(200, gin.H{"ok": true, "reset": true, "reseeded": true, "members": membersN, "months": months})
            return
        }
        c.JSON(200, gin.H{"ok": true, "reset": true})
    }
}

func seedDemo(db *gorm.DB, membersN, months int) error {
    rand.Seed(time.Now().UnixNano())
    // ensure ministries exist
    _ = SeedInitial(db)

    // create admin and finance users if needed
    ensureUserRole(db, "admin")
    ensureUserRole(db, "finance")

    // create pastors if needed
    var pastors []User
    db.Where("role = ?", "pastor").Find(&pastors)
    need := 4 - len(pastors)
    for i := 0; i < need; i++ {
        uname := fmt.Sprintf("pastor%02d", i+1)
        pass := "Pass@123"
        hash, _ := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
        email := fmt.Sprintf("%s@example.com", uname)
        ph := ghPhone()
        u := User{Username: uname, Email: &email, Phone: &ph, PasswordHash: string(hash), Role: "pastor", MustChangePassword: true}
        _ = db.Create(&u).Error
        pastors = append(pastors, u)
    }

    // ministries list
    var ministries []Ministry
    db.Find(&ministries)

    // seed members
    fn := []string{"Nii", "Kofi", "Kwame", "Kojo", "Yaw", "Ama", "Akosua", "Adwoa", "Abena", "Afia", "Esi"}
    ln := []string{"Darko", "Mensah", "Boateng", "Owusu", "Addo", "Amoah", "Osei", "Ankrah", "Sarpong", "Agyeman", "Tetteh", "Dodoo"}
    cities := []string{"Accra"}
    areas := []string{"Awoshie", "Ablekuma", "Dansoman", "Kaneshie", "Odorkor", "Lapaz", "Sowutuom", "Mallam", "Kasoa"}
    marital := []string{"Single", "Married", "Divorced", "Widowed"}

    var createdMembers []Member
    for i := 0; i < membersN; i++ {
        first := pick(fn)
        last := pick(ln)
        g := pick([]string{"Male", "Female"})
        phone := ghPhone()
        email := fmt.Sprintf("%s.%s%03d@example.com", strings.ToLower(first), strings.ToLower(last), rand.Intn(900)+100)
        bday := randDate(time.Date(1975,1,1,0,0,0,0,time.Local), time.Date(2007,12,31,0,0,0,0,time.Local))
        joined := randDate(time.Now().AddDate(-5,0,0), time.Now())
        city := pick(cities)
        area := pick(areas)
        ministryID := pickMinistryID(ministries)
        ms := pick(marital)
        m := Member{
            Code: GenerateMemberCode(db),
            FirstName: first, LastName: last, Gender: &g,
            Phone: &phone, Email: &email, Birthday: &bday,
            City: &city, Area: &area, Active: true,
            DateJoined: &joined, MinistryID: ministryID,
            MaritalStatus: &ms,
            FollowUpStatus: pick([]string{"none","pending","in-progress","completed"}),
        }
        if err := db.Create(&m).Error; err == nil { createdMembers = append(createdMembers, m) }
    }

    // assign heads to ministries randomly
    for _, mi := range ministries {
        var m Member
        if err := db.Where("ministry_id = ?", mi.ID).Order("random()").First(&m).Error; err == nil {
            _ = db.Model(&Ministry{}).Where("id = ?", mi.ID).Update("head_member_id", m.ID).Error
        }
    }

    // auto-assign pastors to members by least load
    for _, m := range createdMembers {
        if m.AssignedPastorID == nil {
            if id := findLeastLoadedPastorID(db); id != nil { _ = db.Model(&Member{}).Where("id = ?", m.ID).Update("assigned_pastor_id", *id).Error }
        }
    }

    // seed attendance for Sundays, Midweek and Prayer in the last 12 weeks
    for w := 0; w < 12; w++ {
        d := lastSunday().AddDate(0,0,-7*w)
        // randomly mark 60-80% present
        presentRate := 0.6 + rand.Float64()*0.2
        for _, m := range createdMembers {
            if rand.Float64() < presentRate {
                a := Attendance{Date: d, Service: "Sunday", MemberID: m.ID}
                _ = db.Where("date = ? AND member_id = ?", d, m.ID).FirstOrCreate(&a).Error
                _ = db.Model(&Member{}).Where("id = ?", m.ID).Update("last_seen", d).Error
            }
        }
        // midweek (Wednesday)
        mw := d.AddDate(0,0,-int((int(d.Weekday())+4)%7)) // approx Wednesday of that week
        rateMW := 0.4 + rand.Float64()*0.2
        for _, m := range createdMembers { if rand.Float64() < rateMW { _ = db.Where("date = ? AND member_id = ?", mw, m.ID).FirstOrCreate(&Attendance{Date: mw, Service: "Midweek", MemberID: m.ID}).Error } }
        // prayer (Friday)
        fr := d.AddDate(0,0,-int((int(d.Weekday())+2)%7)) // approx Friday
        ratePR := 0.3 + rand.Float64()*0.2
        for _, m := range createdMembers { if rand.Float64() < ratePR { _ = db.Where("date = ? AND member_id = ?", fr, m.ID).FirstOrCreate(&Attendance{Date: fr, Service: "Prayer", MemberID: m.ID}).Error } }
    }

    // seed transactions for the last 'months' months
    for i := months-1; i >= 0; i-- {
        start := time.Date(time.Now().Year(), time.Now().Month(), 1, 0,0,0,0, time.Local).AddDate(0, -i, 0)
        days := daysInMonth(start)
        entries := rand.Intn(20) + 20 // 20-40 entries per month
        for j := 0; j < entries; j++ {
            day := rand.Intn(days) + 1
            date := time.Date(start.Year(), start.Month(), day, 12,0,0,0, time.Local)
            t := Transaction{Date: date, Type: pick([]string{"tithe","offering","other"}), Amount: float64(rand.Intn(400)+50)}
            _ = db.Create(&t).Error
        }
    }

    // seed fund requests and expenses
    cats := []string{"Operations","Rent","Utilities","Outreach","Equipment"}
    for k := 0; k < 8; k++ {
        fr := FundRequest{RequestedBy: uint(pastors[rand.Intn(len(pastors))].ID), Purpose: fmt.Sprintf("Request %d", k+1), Amount: float64(rand.Intn(3000)+500), Status: pick([]string{"pending","approved","rejected"})}
        _ = db.Create(&fr).Error
        // if approved, spend 30-100%
        if fr.Status == "approved" {
            spendCount := rand.Intn(3)+1
            remain := fr.Amount
            for i := 0; i < spendCount; i++ {
                amt := minFloat(remain, float64(rand.Intn(int(remain/2)+1)+50))
                if amt <= 0 { break }
                e := Expense{Date: time.Now().AddDate(0,0,-rand.Intn(90)), Category: pick(cats), Amount: amt, FundRequestID: &fr.ID}
                _ = db.Create(&e).Error
                remain -= amt
            }
        }
    }
    // general expenses without fund request
    for i := 0; i < 12; i++ { _ = db.Create(&Expense{Date: time.Now().AddDate(0,0,-rand.Intn(180)), Category: pick(cats), Amount: float64(rand.Intn(2000)+200)}).Error }

    // seed a project and expenses
    start := time.Now().AddDate(0,-3,0)
    p := Project{Name: "Building Renovation", Budget: 50000, StartDate: &start}
    if err := db.Create(&p).Error; err == nil {
        for i := 0; i < 10; i++ {
            e := Expense{Date: time.Now().AddDate(0,0,-rand.Intn(100)), Category: pick(cats), Amount: float64(rand.Intn(4000)+500), ProjectID: &p.ID}
            _ = db.Create(&e).Error
        }
    }

    // theme & events
    curYear := time.Now().Year()
    var th Theme
    db.Where("year = ?", curYear).First(&th)
    if th.ID == 0 { th = Theme{Year: curYear, Title: "Year of Love and Growth"}; _ = db.Create(&th).Error }
    // next 8 weeks events
    for i := 1; i <= 8; i++ {
        dt := time.Now().AddDate(0,0,7*i)
        title := pick([]string{"General Outreach Sunday","Prayer & Fasting","Youth Workshop","Men's Breakfast","Ladies Conference"})
        _ = db.Create(&Event{Title: title, Date: dt}).Error
    }
    // calendar knowledge JSON
    _ = db.Save(&Config{Key: "calendar_knowledge", JSONValue: `{"scriptures":["Jer 29:11","Isa 40:31"],"activities":["Skills Workshop: Media & Sound","Bible Study Small Groups"],"outreachIdeas":["Neighborhood Evangelism Drive","Street Evangelism"]}`, UpdatedAt: time.Now()}).Error

    // sample announcements
    if true {
        now := time.Now()
        a1 := Announcement{Title: "Welcome to the Member Portal", Message: "You can now view your tithes, update your profile and see church updates here.", PublishAt: &now}
        _ = db.Create(&a1).Error
        later := now.AddDate(0,0,7)
        a2 := Announcement{Title: "Community Outreach Saturday", Message: "Join us for community outreach this Saturday at 9am.", PublishAt: &now, ExpireAt: &later}
        _ = db.Create(&a2).Error
    }

    // sample archive items (weddings & namings)
    if len(createdMembers) > 0 {
        idx := rand.Intn(len(createdMembers))
        m1 := createdMembers[idx]
        dt := time.Now().AddDate(0,-rand.Intn(6)-1, -rand.Intn(20))
        _ = db.Create(&ArchiveItem{Type: "wedding", Title: m1.FirstName + "'s Wedding", Date: dt, MemberID: &m1.ID, OtherPersonName: strptr("Spouse (Non-member)")}).Error
        idx2 := rand.Intn(len(createdMembers))
        m2 := createdMembers[idx2]
        d2 := time.Now().AddDate(0,-rand.Intn(8)-1, -rand.Intn(20))
        _ = db.Create(&ArchiveItem{Type: "naming", Title: "Naming Ceremony", Date: d2, MemberID: &m2.ID, Description: strptr("Baby naming and dedication")}).Error
    }

    // create visit assignments for current week for absentees
    week := monday(time.Now())
    var absentees []Member
    cutoff := time.Now().AddDate(0,0,-21)
    db.Where("active = ? AND (last_seen IS NULL OR last_seen < ?)", true, cutoff).Limit(150).Find(&absentees)
    counts := map[uint]int{}
    for _, p := range pastors { counts[p.ID] = 0 }
    for _, m := range absentees {
        var cnt int64
        db.Model(&VisitAssignment{}).Where("week_start = ? AND member_id = ?", week, m.ID).Count(&cnt)
        if cnt > 0 { continue }
        // pick least-loaded pastor
        var pickID uint
        minC := 1<<31 - 1
        for _, p := range pastors { if counts[p.ID] < minC { minC = counts[p.ID]; pickID = p.ID } }
        st := pick([]string{"pending","done","unreachable"})
        _ = db.Create(&VisitAssignment{WeekStart: week, PastorID: pickID, MemberID: m.ID, Status: st}).Error
        counts[pickID]++
    }
    return nil
}

// helpers
func parseIntDefault(s string, def int) int { if s == "" { return def }; var v int; _, err := fmt.Sscanf(s, "%d", &v); if err != nil { return def }; return v }
func pick(arr []string) string { return arr[rand.Intn(len(arr))] }
func pickMinistryID(ms []Ministry) *uint {
    if len(ms) == 0 { return nil }
    id := ms[rand.Intn(len(ms))].ID
    return &id
}
func ghPhone() string {
    prefixes := []string{"024","054","055","059","027","057","026","020","050"}
    b := make([]byte, 7)
    if _, err := crand.Read(b); err == nil {
        for i := range b { b[i] = '0' + (b[i]%10) }
    } else {
        for i := range b { b[i] = byte('0' + rand.Intn(10)) }
    }
    return prefixes[rand.Intn(len(prefixes))] + string(b)
}
func randDate(from, to time.Time) time.Time {
    df := to.Sub(from)
    d := time.Duration(rand.Int63n(int64(df)))
    t := from.Add(d)
    // normalize to midnight
    return time.Date(t.Year(), t.Month(), t.Day(), 0,0,0,0, t.Location())
}
func lastSunday() time.Time {
    now := time.Now()
    d := now
    for d.Weekday() != time.Sunday { d = d.AddDate(0,0,-1) }
    return time.Date(d.Year(), d.Month(), d.Day(), 0,0,0,0, d.Location())
}
func daysInMonth(t time.Time) int { return time.Date(t.Year(), t.Month()+1, 0, 0,0,0,0, t.Location()).Day() }
func minFloat(a, b float64) float64 { if a < b { return a }; return b }
func monday(d time.Time) time.Time { off := (int(d.Weekday()) + 6) % 7; x := d.AddDate(0,0,-off); return time.Date(x.Year(), x.Month(), x.Day(), 0,0,0,0, x.Location()) }

func ensureUserRole(db *gorm.DB, role string) {
    var cnt int64
    db.Model(&User{}).Where("role = ?", role).Count(&cnt)
    if cnt == 0 {
        uname := role
        pass := "Pass@123"
        hash, _ := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
        email := fmt.Sprintf("%s@example.com", uname)
        ph := ghPhone()
        _ = db.Create(&User{Username: uname, Email: &email, Phone: &ph, PasswordHash: string(hash), Role: role, MustChangePassword: true}).Error
    }
}

func strptr(s string) *string { return &s }
