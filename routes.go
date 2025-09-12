package main

import (
	"net/http"
	"strconv"
	"time"

	"encoding/json"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// Summary
func SummaryHandler(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var memberCount int64
		db.Model(&Member{}).Count(&memberCount)
		// This month giving
		start := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.Local)
		var sum struct{ Total float64 }
		db.Model(&Transaction{}).Select("COALESCE(SUM(amount),0) as total").Where("date >= ?", start).Scan(&sum)
		// Upcoming birthdays in 30 days
		var members []Member
		db.Find(&members)
		ups := computeUpcomingBirthdays(members, 30)
		// Basic attendance stats: last service headcount
		var latest struct{ Date time.Time }
		db.Model(&Attendance{}).Select("MAX(date) as date").Scan(&latest)
		var headcount int64
		if !latest.Date.IsZero() {
			db.Model(&Attendance{}).Where("date = ?", latest.Date).Count(&headcount)
		}
		c.JSON(http.StatusOK, gin.H{"members": memberCount, "thisMonthGiving": sum.Total, "upcomingBirthdays": len(ups), "lastServiceHeadcount": headcount})
	}
}

// Birthdays
func UpcomingBirthdaysHandler(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var members []Member
		db.Find(&members)
		c.JSON(http.StatusOK, computeUpcomingBirthdays(members, 30))
	}
}

type Upcoming struct {
	ID       uint      `json:"id"`
	Name     string    `json:"name"`
	Birthday string    `json:"birthday"`
	Date     time.Time `json:"date"`
	Turns    int       `json:"turns"`
}

func computeUpcomingBirthdays(ms []Member, days int) []Upcoming {
	now := time.Now()
	end := now.AddDate(0, 0, days)
	out := []Upcoming{}
	for _, m := range ms {
		if m.Birthday == nil {
			continue
		}
		bd := *m.Birthday
		next := time.Date(now.Year(), bd.Month(), bd.Day(), 0, 0, 0, 0, time.Local)
		if next.Before(now) {
			next = next.AddDate(1, 0, 0)
		}
		if !next.After(end) {
			turns := next.Year() - bd.Year()
			out = append(out, Upcoming{ID: m.ID, Name: m.FirstName + " " + m.LastName, Birthday: bd.Format("2006-01-02"), Date: next, Turns: turns})
		}
	}
	// naive sort soonest first
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Date.Before(out[i].Date) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// Ministries
func ListMinistries(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var items []Ministry
		db.Preload("HeadMember").Order("name asc").Find(&items)
		c.JSON(200, items)
	}
}

func CreateMinistry(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Name         string
			HeadMemberID *uint `json:"headMemberId"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		if in.Name == "" {
			c.JSON(400, gin.H{"error": "name required"})
			return
		}
		m := Ministry{Name: in.Name, HeadMemberID: in.HeadMemberID}
		if err := db.Create(&m).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		db.Preload("HeadMember").First(&m, m.ID)
		c.JSON(201, m)
	}
}

func UpdateMinistry(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        id := c.Param("id")
        var in struct {
            Name         *string `json:"name"`
            HeadMemberID *uint   `json:"headMemberId"`
        }
        if err := c.BindJSON(&in); err != nil {
            c.JSON(400, gin.H{"error": err.Error()})
            return
        }
        updates := map[string]any{}
        if in.Name != nil {
            updates["name"] = *in.Name
        }
        if in.HeadMemberID != nil {
            // If 0 is provided, clear the head (set NULL). Otherwise set to the provided member ID.
            if *in.HeadMemberID == 0 {
                updates["head_member_id"] = nil
            } else {
                updates["head_member_id"] = *in.HeadMemberID
            }
        }
        if err := db.Model(&Ministry{}).Where("id = ?", id).Updates(updates).Error; err != nil {
            c.JSON(400, gin.H{"error": err.Error()})
            return
        }
        var out Ministry
        db.Preload("HeadMember").First(&out, id)
        c.JSON(200, out)
    }
}

func DeleteMinistry(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := db.Delete(&Ministry{}, id).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.Status(204)
	}
}

// Members
func ListMembers(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db.Preload("Ministry").Preload("AssignedPastor").Order("last_name asc, first_name asc").Model(&Member{})
		if v := c.Query("ministryId"); v != "" {
			q = q.Where("ministry_id = ?", v)
		}
		if v := c.Query("pastorId"); v != "" {
			q = q.Where("assigned_pastor_id = ?", v)
		}
		if v := c.Query("followUpStatus"); v != "" {
			q = q.Where("follow_up_status = ?", v)
		}
		if v := c.Query("absentDays"); v != "" {
			if d, err := time.ParseDuration(v + "24h"); err == nil {
				cutoff := time.Now().Add(-d)
				q = q.Where("last_seen IS NULL OR last_seen < ?", cutoff)
			}
		}
		var items []Member
		q.Find(&items)
		c.JSON(200, items)
	}
}

func CreateMember(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			FirstName             string  `json:"firstName"`
			LastName              string  `json:"lastName"`
			Gender                *string `json:"gender"`
			Phone                 *string `json:"phone"`
			AltPhone              *string `json:"altPhone"`
			Email                 *string `json:"email"`
			Birthday              *string `json:"birthday"` // YYYY-MM-DD
			Address               *string `json:"address"`
			City                  *string `json:"city"`
			Area                  *string `json:"area"`
			Landmark              *string `json:"landmark"`
			MaritalStatus         *string `json:"maritalStatus"`
			SpouseName            *string `json:"spouseName"`
			ChildrenCount         *int    `json:"childrenCount"`
			Occupation            *string `json:"occupation"`
			Employer              *string `json:"employer"`
			MinistryID            *uint   `json:"ministryId"`
			DateJoined            *string `json:"dateJoined"` // YYYY-MM-DD
			Baptized              *bool   `json:"baptized"`
			BaptismLocation       *string `json:"baptismLocation"`
			NextBaptismDate       *string `json:"nextBaptismDate"` // YYYY-MM-DD
			EmergencyContactName  *string `json:"emergencyContactName"`
			EmergencyContactPhone *string `json:"emergencyContactPhone"`
			AssignedPastorID      *uint   `json:"assignedPastorId"`
			FollowUpStatus        *string `json:"followUpStatus"`
			Notes                 *string `json:"notes"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var bday *time.Time
		if in.Birthday != nil && *in.Birthday != "" {
			if t, err := time.Parse("2006-01-02", *in.Birthday); err == nil {
				bday = &t
			}
		}
		var joined *time.Time
		if in.DateJoined != nil && *in.DateJoined != "" {
			if t, err := time.Parse("2006-01-02", *in.DateJoined); err == nil {
				joined = &t
			}
		}
		baptized := false
		if in.Baptized != nil {
			baptized = *in.Baptized
		}
		var nextBaptism *time.Time
		if in.NextBaptismDate != nil && *in.NextBaptismDate != "" {
			if t, err := time.Parse("2006-01-02", *in.NextBaptismDate); err == nil {
				nextBaptism = &t
			}
		}
		status := "pending"
		if in.FollowUpStatus != nil && *in.FollowUpStatus != "" {
			status = *in.FollowUpStatus
		}
		assignedID := in.AssignedPastorID
		if assignedID == nil {
			if id := findLeastLoadedPastorID(db); id != nil {
				assignedID = id
			}
		}
		m := Member{
			Code:      GenerateMemberCode(db),
			FirstName: in.FirstName, LastName: in.LastName,
			Gender: in.Gender,
			Phone:  in.Phone, AltPhone: in.AltPhone, Email: in.Email,
			Birthday: bday,
			Address:  in.Address, City: in.City, Area: in.Area, Landmark: in.Landmark,
			MaritalStatus: in.MaritalStatus, SpouseName: in.SpouseName, ChildrenCount: in.ChildrenCount,
			Occupation: in.Occupation, Employer: in.Employer,
			Active: true, MinistryID: in.MinistryID,
			DateJoined: joined, Baptized: baptized, BaptismLocation: in.BaptismLocation, NextBaptismDate: nextBaptism,
			EmergencyContactName: in.EmergencyContactName, EmergencyContactPhone: in.EmergencyContactPhone,
			AssignedPastorID: assignedID,
			FollowUpStatus:   status, Notes: in.Notes,
		}
		if err := db.Create(&m).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		// Create linked portal user for the member (role=member) and send SMS if phone exists
		// Username: use member code for uniqueness
		if m.ID != 0 {
			// Generate temp password and create user if not already linked
			if m.UserID == nil {
				uname := m.Code
				tempPass := genTempPassword(10)
				hash, _ := bcrypt.GenerateFromPassword([]byte(tempPass), bcrypt.DefaultCost)
				var emailPtr *string = m.Email
				var phonePtr *string = m.Phone
				u := User{Username: uname, Email: emailPtr, Phone: phonePtr, PasswordHash: string(hash), Role: "member", MustChangePassword: true}
				if err := db.Create(&u).Error; err == nil {
					_ = db.Model(&Member{}).Where("id = ?", m.ID).Update("user_id", u.ID).Error
					m.UserID = &u.ID
					// SMS credentials if phone present
					if u.Phone != nil && *u.Phone != "" {
						go func(u User, pass string) {
							if f, ok := formatGH(*u.Phone); ok {
								tmpl := getenv("CREATEUSER_SMS_TEMPLATE", "Hello {username}, your REFTI portal access is ready. Username: {username}, Temp Password: {password}. Please log in and change your password.")
								msg := strings.ReplaceAll(tmpl, "{username}", u.Username)
								msg = strings.ReplaceAll(msg, "{password}", pass)
								msg = strings.ReplaceAll(msg, "{role}", u.Role)
								// Optional: include portal login URL if configured
								portalURL := getenv("PORTAL_LOGIN_URL", "")
								msg = strings.ReplaceAll(msg, "{portalUrl}", portalURL)
								if portalURL != "" && !strings.Contains(strings.ToLower(msg), strings.ToLower(portalURL)) {
									msg = msg + " Login: " + portalURL
								}
								_ = sendSMSViaMnotify([]string{f}, msg)
							}
						}(u, tempPass)
					}
				}
			}
		}
		db.Preload("Ministry").Preload("AssignedPastor").First(&m, m.ID)
		c.JSON(201, m)
	}
}

func UpdateMember(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var in struct {
			FirstName             *string `json:"firstName"`
			LastName              *string `json:"lastName"`
			Gender                *string `json:"gender"`
			Phone                 *string `json:"phone"`
			AltPhone              *string `json:"altPhone"`
			Email                 *string `json:"email"`
			Birthday              *string `json:"birthday"`
			Address               *string `json:"address"`
			City                  *string `json:"city"`
			Area                  *string `json:"area"`
			Landmark              *string `json:"landmark"`
			MaritalStatus         *string `json:"maritalStatus"`
			SpouseName            *string `json:"spouseName"`
			ChildrenCount         *int    `json:"childrenCount"`
			Occupation            *string `json:"occupation"`
			Employer              *string `json:"employer"`
			Active                *bool   `json:"active"`
			MinistryID            *uint   `json:"ministryId"`
			DateJoined            *string `json:"dateJoined"`
			Baptized              *bool   `json:"baptized"`
			BaptismLocation       *string `json:"baptismLocation"`
			NextBaptismDate       *string `json:"nextBaptismDate"`
			EmergencyContactName  *string `json:"emergencyContactName"`
			EmergencyContactPhone *string `json:"emergencyContactPhone"`
			AssignedPastorID      *uint   `json:"assignedPastorId"`
			FollowUpStatus        *string `json:"followUpStatus"`
			Notes                 *string `json:"notes"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		updates := map[string]any{}
		if in.FirstName != nil {
			updates["first_name"] = *in.FirstName
		}
		if in.LastName != nil {
			updates["last_name"] = *in.LastName
		}
		if in.Gender != nil {
			updates["gender"] = in.Gender
		}
		if in.Phone != nil {
			updates["phone"] = in.Phone
		}
		if in.AltPhone != nil {
			updates["alt_phone"] = in.AltPhone
		}
		if in.Email != nil {
			updates["email"] = in.Email
		}
		if in.Birthday != nil {
			if *in.Birthday == "" {
				updates["birthday"] = nil
			} else if t, err := time.Parse("2006-01-02", *in.Birthday); err == nil {
				updates["birthday"] = t
			}
		}
		if in.Address != nil {
			updates["address"] = in.Address
		}
		if in.City != nil {
			updates["city"] = in.City
		}
		if in.Area != nil {
			updates["area"] = in.Area
		}
		if in.Landmark != nil {
			updates["landmark"] = in.Landmark
		}
		if in.MaritalStatus != nil {
			updates["marital_status"] = in.MaritalStatus
		}
		if in.SpouseName != nil {
			updates["spouse_name"] = in.SpouseName
		}
		if in.ChildrenCount != nil {
			updates["children_count"] = in.ChildrenCount
		}
		if in.Occupation != nil {
			updates["occupation"] = in.Occupation
		}
		if in.Employer != nil {
			updates["employer"] = in.Employer
		}
		if in.Active != nil {
			updates["active"] = *in.Active
		}
		if in.MinistryID != nil {
			updates["ministry_id"] = in.MinistryID
		}
		if in.DateJoined != nil {
			if *in.DateJoined == "" {
				updates["date_joined"] = nil
			} else if t, err := time.Parse("2006-01-02", *in.DateJoined); err == nil {
				updates["date_joined"] = t
			}
		}
		if in.Baptized != nil {
			updates["baptized"] = *in.Baptized
		}
		if in.BaptismLocation != nil {
			updates["baptism_location"] = in.BaptismLocation
		}
		if in.NextBaptismDate != nil {
			if *in.NextBaptismDate == "" {
				updates["next_baptism_date"] = nil
			} else if t, err := time.Parse("2006-01-02", *in.NextBaptismDate); err == nil {
				updates["next_baptism_date"] = t
			}
		}
		if in.EmergencyContactName != nil {
			updates["emergency_contact_name"] = in.EmergencyContactName
		}
		if in.EmergencyContactPhone != nil {
			updates["emergency_contact_phone"] = in.EmergencyContactPhone
		}
		if in.AssignedPastorID != nil {
			updates["assigned_pastor_id"] = in.AssignedPastorID
		}
		if in.FollowUpStatus != nil {
			updates["follow_up_status"] = *in.FollowUpStatus
		}
		if in.Notes != nil {
			updates["notes"] = in.Notes
		}
		if err := db.Model(&Member{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var out Member
		db.Preload("Ministry").Preload("AssignedPastor").First(&out, id)
		c.JSON(200, out)
	}
}

// Lookup a member by unique code (for USSD/payment integrations)
func GetMemberByCode(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		code := c.Param("code")
		var m Member
		if err := db.Preload("Ministry").Preload("AssignedPastor").Where("code = ?", code).First(&m).Error; err != nil {
			c.JSON(404, gin.H{"error": "not found"})
			return
		}
		c.JSON(200, m)
	}
}

func DeleteMember(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := db.Delete(&Member{}, id).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.Status(204)
	}
}

// helper: find pastor with least assigned members
func findLeastLoadedPastorID(db *gorm.DB) *uint {
	type Row struct {
		ID  uint
		Cnt int
	}
	var rows []Row
	db.Table("users u").
		Select("u.id as id, COALESCE(COUNT(m.id),0) as cnt").
		Joins("LEFT JOIN members m ON m.assigned_pastor_id = u.id AND m.active = ?", true).
		Where("u.role = ?", "pastor").
		Group("u.id").
		Order("cnt asc, u.id asc").
		Limit(1).
		Scan(&rows)
	if len(rows) == 0 {
		return nil
	}
	id := rows[0].ID
	return &id
}

// Pastors auto-suggestion endpoint
func SuggestPastor(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := findLeastLoadedPastorID(db)
		if id == nil {
			c.JSON(200, gin.H{"pastor": nil})
			return
		}
		var u User
		if err := db.First(&u, *id).Error; err != nil {
			c.JSON(200, gin.H{"pastor": nil})
			return
		}
		c.JSON(200, gin.H{"pastor": gin.H{"id": u.ID, "username": u.Username, "role": u.Role}})
	}
}

// Theme & Calendar
func GetTheme(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		year := time.Now().Year()
		if v := c.Query("year"); v != "" {
			if y, err := strconv.Atoi(v); err == nil {
				year = y
			}
		}
		var t Theme
		db.Where("year = ?", year).First(&t)
		if t.ID == 0 {
			c.JSON(200, gin.H{"year": year, "title": ""})
			return
		}
		c.JSON(200, t)
	}
}

func SetTheme(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Year  int    `json:"year"`
			Title string `json:"title"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		if in.Year == 0 {
			in.Year = time.Now().Year()
		}
		var t Theme
		if err := db.Where("year = ?", in.Year).First(&t).Error; err != nil || t.ID == 0 {
			t = Theme{Year: in.Year, Title: in.Title}
			_ = db.Create(&t).Error
		} else {
			db.Model(&t).Update("title", in.Title)
		}
		c.JSON(200, t)
	}
}

func ListEvents(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db.Model(&Event{})
		if v := c.Query("from"); v != "" {
			if t, err := time.Parse("2006-01-02", v); err == nil {
				q = q.Where("date >= ?", t)
			}
		}
		if v := c.Query("to"); v != "" {
			if t, err := time.Parse("2006-01-02", v); err == nil {
				q = q.Where("date <= ?", t)
			}
		}
		if v := c.Query("ministryId"); v != "" {
			q = q.Where("ministry_id = ?", v)
		}
		var items []Event
		q.Order("date asc").Find(&items)
		c.JSON(200, items)
	}
}

func CreateEvent(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Title      string `json:"title"`
			Date       string `json:"date"`
			MinistryID *uint  `json:"ministryId"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		d, err := time.Parse("2006-01-02", in.Date)
		if err != nil {
			c.JSON(400, gin.H{"error": "invalid date"})
			return
		}
		e := Event{Title: in.Title, Date: d, MinistryID: in.MinistryID}
		if err := db.Create(&e).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.JSON(201, e)
	}
}

// Youth plan generator
func GenerateYouthPlan(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Year   int     `json:"year"`
			Month  int     `json:"month"`
			Focus  string  `json:"focus"`
			Budget float64 `json:"budget"`
			Apply  bool    `json:"apply"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		if in.Year == 0 {
			in.Year = time.Now().Year()
		}
		if in.Month < 1 || in.Month > 12 {
			c.JSON(400, gin.H{"error": "invalid month"})
			return
		}
		// load knowledge base if available
		var knowledge struct {
			Scriptures    []string `json:"scriptures"`
			Activities    []string `json:"activities"`
			OutreachIdeas []string `json:"outreachIdeas"`
		}
		var cfg Config
		if err := db.First(&cfg, "key = ?", "calendar_knowledge").Error; err == nil && cfg.JSONValue != "" {
			_ = json.Unmarshal([]byte(cfg.JSONValue), &knowledge)
		}
		// generator: 4 activities across the month, mixing prayer, outreach, skills, celebration with knowledge hints
		first := time.Date(in.Year, time.Month(in.Month), 1, 0, 0, 0, 0, time.Local)
		weeks := []int{3, 10, 17, 24}
		fallback := []string{"Prayer & Planning Night", "Community Outreach", "Skills Workshop", "Youth Celebration Service"}
		titles := make([]string, 4)
		for i := 0; i < 4; i++ {
			pick := fallback[i]
			if i == 0 && len(knowledge.Scriptures) > 0 {
				pick = "Prayer Night — " + knowledge.Scriptures[0]
			}
			if i == 1 && len(knowledge.OutreachIdeas) > 0 {
				pick = knowledge.OutreachIdeas[0]
			}
			if i == 2 && len(knowledge.Activities) > 0 {
				pick = knowledge.Activities[0]
			}
			if i == 3 && len(knowledge.Scriptures) > 1 {
				pick = "Celebration — " + knowledge.Scriptures[1]
			}
			titles[i] = pick
		}
		events := []Event{}
		var youthMin Ministry
		db.Where("name = ?", "Youth Ministry").First(&youthMin)
		var mid *uint
		if youthMin.ID != 0 {
			mid = &youthMin.ID
		}
		for i := range weeks {
			d := first.AddDate(0, 0, weeks[i]-1)
			events = append(events, Event{Title: titles[i], Date: d, MinistryID: mid})
		}
		if in.Apply {
			for _, e := range events {
				_ = db.Create(&e).Error
			}
		}
		// return suggestion preview
		out := make([]map[string]any, len(events))
		for i, e := range events {
			out[i] = map[string]any{"title": e.Title, "date": e.Date.Format("2006-01-02"), "ministryId": e.MinistryID}
		}
		c.JSON(200, gin.H{"events": out})
	}
}

// Finance: Fund Requests & Expenses
func ListFundRequests(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db.Model(&FundRequest{})
		if v := c.Query("status"); v != "" {
			q = q.Where("status = ?", v)
		}
		if v := c.Query("ministryId"); v != "" {
			q = q.Where("ministry_id = ?", v)
		}
		var items []FundRequest
		q.Order("created_at desc").Find(&items)
		c.JSON(200, items)
	}
}

func CreateFundRequest(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := c.MustGet("user").(User)
		var in struct {
			Purpose    string  `json:"purpose"`
			Amount     float64 `json:"amount"`
			MinistryID *uint   `json:"ministryId"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		fr := FundRequest{RequestedBy: u.ID, Purpose: in.Purpose, Amount: in.Amount, MinistryID: in.MinistryID, Status: "pending"}
		if err := db.Create(&fr).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.JSON(201, fr)
	}
}

func UpdateFundRequest(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var in struct {
			Status string `json:"status"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		if in.Status != "approved" && in.Status != "rejected" && in.Status != "pending" {
			c.JSON(400, gin.H{"error": "invalid status"})
			return
		}
		if err := db.Model(&FundRequest{}).Where("id = ?", id).Update("status", in.Status).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var out FundRequest
		db.First(&out, id)
		c.JSON(200, out)
	}
}

func ListExpenses(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var items []Expense
		db.Order("date desc").Find(&items)
		c.JSON(200, items)
	}
}

func CreateExpense(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Date          string  `json:"date"`
			Category      string  `json:"category"`
			Amount        float64 `json:"amount"`
			Memo          *string `json:"memo"`
			FundRequestID *uint   `json:"fundRequestId"`
			ProjectID     *uint   `json:"projectId"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		d, err := time.Parse("2006-01-02", in.Date)
		if err != nil {
			c.JSON(400, gin.H{"error": "invalid date"})
			return
		}
		e := Expense{Date: d, Category: in.Category, Amount: in.Amount, Memo: in.Memo, FundRequestID: in.FundRequestID, ProjectID: in.ProjectID}
		if err := db.Create(&e).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.JSON(201, e)
	}
}

// Finance balance summary
func FinanceBalance(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var giving struct{ Total float64 }
		var expenses struct{ Total float64 }
		db.Model(&Transaction{}).Select("COALESCE(SUM(amount),0) as total").Scan(&giving)
		db.Model(&Expense{}).Select("COALESCE(SUM(amount),0) as total").Scan(&expenses)
		bank := giving.Total - expenses.Total
		// Approved requests reservation minus expenses linked to those requests
		var approved []FundRequest
		db.Where("status = ?", "approved").Find(&approved)
		var reserved float64
		for _, fr := range approved {
			var spent struct{ Total float64 }
			db.Model(&Expense{}).Select("COALESCE(SUM(amount),0) as total").Where("fund_request_id = ?", fr.ID).Scan(&spent)
			remain := fr.Amount - spent.Total
			if remain > 0 {
				reserved += remain
			}
		}
		c.JSON(200, gin.H{"givingTotal": giving.Total, "expenseTotal": expenses.Total, "bankBalance": bank, "approvedReservations": reserved, "availableBalance": bank - reserved})
	}
}

// Projects
func ListProjects(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var items []Project
		db.Order("created_at desc").Find(&items)
		// augment with spent via expenses
		type Out struct {
			Project
			Spent float64 `json:"spent"`
		}
		out := make([]Out, len(items))
		for i, p := range items {
			var s struct{ Total float64 }
			db.Model(&Expense{}).Select("COALESCE(SUM(amount),0) as total").Where("project_id = ?", p.ID).Scan(&s)
			out[i] = Out{Project: p, Spent: s.Total}
		}
		c.JSON(200, out)
	}
}

func CreateProject(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Name      string  `json:"name"`
			Budget    float64 `json:"budget"`
			StartDate *string `json:"startDate"`
			EndDate   *string `json:"endDate"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var sd, ed *time.Time
		if in.StartDate != nil && *in.StartDate != "" {
			if t, err := time.Parse("2006-01-02", *in.StartDate); err == nil {
				sd = &t
			}
		}
		if in.EndDate != nil && *in.EndDate != "" {
			if t, err := time.Parse("2006-01-02", *in.EndDate); err == nil {
				ed = &t
			}
		}
		p := Project{Name: in.Name, Budget: in.Budget, StartDate: sd, EndDate: ed}
		if err := db.Create(&p).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.JSON(201, p)
	}
}

// Calendar knowledge storage
func GetCalendarKnowledge(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var cfg Config
		if err := db.First(&cfg, "key = ?", "calendar_knowledge").Error; err != nil {
			c.JSON(200, gin.H{"key": "calendar_knowledge", "jsonValue": "{}"})
			return
		}
		c.JSON(200, cfg)
	}
}

func SetCalendarKnowledge(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in Config
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		if in.Key == "" {
			in.Key = "calendar_knowledge"
		}
		in.UpdatedAt = time.Now()
		if err := db.Save(&in).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.JSON(200, in)
	}
}

// Transactions
func ListTransactions(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var items []Transaction
		db.Order("date desc").Find(&items)
		c.JSON(200, items)
	}
}

func CreateTransaction(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        var in struct {
            Date     time.Time `json:"date"`
            Type     string    `json:"type"`
            Amount   float64   `json:"amount"`
            Memo     *string   `json:"memo"`
            MemberID *uint     `json:"memberId"`
        }
        if err := c.BindJSON(&in); err != nil {
            c.JSON(400, gin.H{"error": err.Error()})
            return
        }
        if in.Type == "" {
            in.Type = "other"
        }
        // Enforce: Tithe must be attached to a member
        if strings.ToLower(in.Type) == "tithe" && (in.MemberID == nil || *in.MemberID == 0) {
            c.JSON(400, gin.H{"error": "tithe requires memberId"})
            return
        }
        t := Transaction{Date: in.Date, Type: in.Type, Amount: in.Amount, Memo: in.Memo, MemberID: in.MemberID}
        if err := db.Create(&t).Error; err != nil {
            c.JSON(400, gin.H{"error": err.Error()})
            return
        }
        c.JSON(201, t)
    }
}

// Users (for selecting pastors/assignees)
func ListUsers(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		role := c.Query("role")
		q := db.Model(&User{})
		if role != "" {
			q = q.Where("role = ?", role)
		}
		var users []User
		q.Order("username asc").Find(&users)
		type U struct {
			ID       uint    `json:"id"`
			Username string  `json:"username"`
			Role     string  `json:"role"`
			Email    *string `json:"email,omitempty"`
			Phone    *string `json:"phone,omitempty"`
		}
		out := make([]U, len(users))
		for i, u := range users {
			out[i] = U{ID: u.ID, Username: u.Username, Role: u.Role, Email: u.Email, Phone: u.Phone}
		}
		c.JSON(200, out)
	}
}

// Update or delete users (superadmin only; wired in main.go)
func UpdateUser(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var in struct {
			Email *string `json:"email"`
			Phone *string `json:"phone"`
			Role  *string `json:"role"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		updates := map[string]any{}
		if in.Email != nil {
			updates["email"] = in.Email
		}
		if in.Phone != nil {
			updates["phone"] = in.Phone
		}
		if in.Role != nil {
			updates["role"] = *in.Role
		}
		if len(updates) == 0 {
			c.JSON(400, gin.H{"error": "no fields"})
			return
		}
		if err := db.Model(&User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var u User
		db.First(&u, id)
		c.JSON(200, gin.H{"id": u.ID, "username": u.Username, "role": u.Role, "email": u.Email, "phone": u.Phone})
	}
}

func DeleteUser(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")

		// Check if user is referenced by any members
		var memberCount int64
		db.Model(&Member{}).Where("user_id = ? OR assigned_pastor_id = ?", id, id).Count(&memberCount)
		if memberCount > 0 {
			c.JSON(400, gin.H{"error": "Cannot delete user: user is referenced by member records. Please reassign or remove member references first."})
			return
		}

		// Check if user is referenced by any visit assignments
		var visitCount int64
		db.Model(&VisitAssignment{}).Where("pastor_id = ?", id).Count(&visitCount)
		if visitCount > 0 {
			c.JSON(400, gin.H{"error": "Cannot delete user: user is referenced by visit assignments. Please reassign or remove visit assignments first."})
			return
		}

		// Check if user is referenced by any fund requests
		var fundRequestCount int64
		db.Model(&FundRequest{}).Where("requested_by = ?", id).Count(&fundRequestCount)
		if fundRequestCount > 0 {
			c.JSON(400, gin.H{"error": "Cannot delete user: user is referenced by fund requests. Please reassign or remove fund requests first."})
			return
		}

		if err := db.Delete(&User{}, id).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.Status(204)
	}
}

// Attendance
func RecordAttendance(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Date             string `json:"date"` // YYYY-MM-DD
			Service          string `json:"service"`
			PresentMemberIDs []uint `json:"presentMemberIds"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		d, err := time.Parse("2006-01-02", in.Date)
		if err != nil {
			c.JSON(400, gin.H{"error": "invalid date"})
			return
		}
		// create attendance rows and update last seen
		for _, id := range in.PresentMemberIDs {
			a := Attendance{Date: d, Service: in.Service, MemberID: id}
			if err := db.Where("date = ? AND member_id = ?", d, id).FirstOrCreate(&a).Error; err != nil {
				c.JSON(400, gin.H{"error": err.Error()})
				return
			}
			db.Model(&Member{}).Where("id = ?", id).Update("last_seen", d)
		}
		c.JSON(200, gin.H{"saved": len(in.PresentMemberIDs)})
	}
}

func ListAbsentees(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 21
		if v := c.Query("days"); v != "" {
			if d, err := time.ParseDuration(v + "24h"); err == nil {
				days = int(d.Hours() / 24)
			}
		}
		cutoff := time.Now().AddDate(0, 0, -days)
		var items []Member
		db.Where("active = ? AND (last_seen IS NULL OR last_seen < ?)", true, cutoff).Order("last_seen NULLS FIRST, last_name asc").Find(&items)
		c.JSON(200, items)
	}
}

// Visit assignments
func GenerateVisits(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		weekStr := c.Query("weekStart")
		var weekStart time.Time
		var err error
		if weekStr == "" {
			now := time.Now()
			// compute Monday
			offset := (int(now.Weekday()) + 6) % 7
			weekStart = time.Date(now.Year(), now.Month(), now.Day()-offset, 0, 0, 0, 0, time.Local)
		} else {
			weekStart, err = time.Parse("2006-01-02", weekStr)
			if err != nil {
				c.JSON(400, gin.H{"error": "invalid weekStart"})
				return
			}
		}
		// get absentees > 21 days
		var absentees []Member
		cutoff := time.Now().AddDate(0, 0, -21)
		db.Where("active = ? AND (last_seen IS NULL OR last_seen < ?)", true, cutoff).Find(&absentees)
		// get pastors
		var pastors []User
		db.Where("role = ?", "pastor").Find(&pastors)
		if len(pastors) == 0 || len(absentees) == 0 {
			c.JSON(200, gin.H{"created": 0})
			return
		}
		// count existing assignments for week
		counts := map[uint]int{}
		for _, p := range pastors {
			counts[p.ID] = 0
		}
		var exists []VisitAssignment
		db.Where("week_start = ?", weekStart).Find(&exists)
		for _, a := range exists {
			counts[a.PastorID]++
		}
		// distribute
		created := 0
		for _, m := range absentees {
			// skip if already assigned this week
			var cnt int64
			db.Model(&VisitAssignment{}).Where("week_start = ? AND member_id = ?", weekStart, m.ID).Count(&cnt)
			if cnt > 0 {
				continue
			}
			// pick least count pastor
			var pick uint
			min := 1<<31 - 1
			for _, p := range pastors {
				if counts[p.ID] < min {
					min = counts[p.ID]
					pick = p.ID
				}
			}
			va := VisitAssignment{WeekStart: weekStart, PastorID: pick, MemberID: m.ID, Status: "pending"}
			if err := db.Create(&va).Error; err == nil {
				created++
				counts[pick]++
			}
		}
		c.JSON(200, gin.H{"created": created, "weekStart": weekStart.Format("2006-01-02")})
	}
}

func ListVisits(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db.Preload("Pastor").Preload("Member")
		if v := c.Query("weekStart"); v != "" {
			if t, err := time.Parse("2006-01-02", v); err == nil {
				q = q.Where("week_start = ?", t)
			}
		}
		if v := c.Query("pastorId"); v != "" {
			q = q.Where("pastor_id = ?", v)
		}
		var items []VisitAssignment
		q.Order("week_start desc, pastor_id asc").Find(&items)
		c.JSON(200, items)
	}
}

func UpdateVisit(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var in struct {
			Status *string `json:"status"`
			Notes  *string `json:"notes"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		updates := map[string]any{}
		if in.Status != nil {
			updates["status"] = *in.Status
		}
		if in.Notes != nil {
			updates["notes"] = in.Notes
		}
		if err := db.Model(&VisitAssignment{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var out VisitAssignment
		db.Preload("Pastor").Preload("Member").First(&out, id)
		c.JSON(200, out)
	}
}

// Suggestions (computed)
func ListSuggestions(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		out := []map[string]any{}
		// attendance trend: compare last 4 vs previous 4 service headcounts
		var dates []time.Time
		db.Model(&Attendance{}).Select("date").Group("date").Order("date desc").Limit(8).Scan(&dates)
		var headcounts []int64
		for _, d := range dates {
			var n int64
			db.Model(&Attendance{}).Where("date = ?", d).Count(&n)
			headcounts = append(headcounts, n)
		}
		if len(headcounts) >= 8 {
			var a1, a2 int64
			for i := 0; i < 4; i++ {
				a1 += headcounts[i]
				a2 += headcounts[i+4]
			}
			if a1*100 < a2*90 { // >10% drop
				out = append(out, map[string]any{
					"kind":    "attendance",
					"message": "Attendance dropped >10% over the last 4 services. Suggest: mobilize follow-up, plan a youth-focused service, and encourage testimonies.",
					"data":    gin.H{"last4": a1, "prev4": a2},
				})
			}
		}
		// absentees count
		cutoff := time.Now().AddDate(0, 0, -21)
		var abs int64
		db.Model(&Member{}).Where("active = ? AND (last_seen IS NULL OR last_seen < ?)", true, cutoff).Count(&abs)
		if abs > 0 {
			out = append(out, map[string]any{
				"kind":    "followup",
				"message": "There are members absent for 3+ weeks. Generate weekly visit assignments and schedule phone check-ins.",
				"data":    gin.H{"absentees": abs},
			})
		}
		c.JSON(200, out)
	}
}

// Metrics
func AttendanceTrend(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var dates []time.Time
		db.Model(&Attendance{}).Select("date").Group("date").Order("date asc").Find(&dates)
		out := make([]map[string]any, 0, len(dates))
		for _, d := range dates {
			var n int64
			db.Model(&Attendance{}).Where("date = ?", d).Count(&n)
			out = append(out, map[string]any{"date": d, "count": n})
		}
		c.JSON(200, out)
	}
}

func FinanceMonthly(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		// last 6 months
		now := time.Now()
		series := make([]map[string]any, 0, 6)
		for i := 5; i >= 0; i-- {
			t := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local).AddDate(0, -i, 0)
			next := t.AddDate(0, 1, 0)
			var giving struct{ Total float64 }
			var expense struct{ Total float64 }
			db.Model(&Transaction{}).Select("COALESCE(SUM(amount),0) as total").Where("date >= ? AND date < ?", t, next).Scan(&giving)
			db.Model(&Expense{}).Select("COALESCE(SUM(amount),0) as total").Where("date >= ? AND date < ?", t, next).Scan(&expense)
			series = append(series, map[string]any{"month": t.Format("2006-01"), "giving": giving.Total, "expenses": expense.Total})
		}
		c.JSON(200, series)
	}
}

// Exports
func ExportMembers(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) { exportCSV(c, db, "members") }
}

// SMS endpoints
func SendSMSMembers(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			MemberIDs []uint `json:"memberIds"`
			Message   string `json:"message"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		if len(in.MemberIDs) == 0 {
			c.JSON(400, gin.H{"error": "no recipients"})
			return
		}
		// personalize per-member to support {firstName}, etc.
		var ms []Member
		db.Find(&ms, in.MemberIDs)
		sent := 0
		for _, m := range ms {
			nums := collectMemberNumbers(db, []uint{m.ID})
			if len(nums) == 0 {
				continue
			}
			msg := personalizeMemberMessage(db, m, in.Message)
			if err := sendSMSViaMnotify(nums, msg); err == nil {
				sent += len(nums)
			}
		}
		c.JSON(200, gin.H{"sent": sent})
	}
}

func SendSMSMinistry(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			MinistryID uint   `json:"ministryId"`
			Target     string `json:"target"`
			Message    string `json:"message"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var ids []uint
		if strings.ToLower(in.Target) == "head" || strings.ToLower(in.Target) == "all" {
			var mi Ministry
			if err := db.Preload("HeadMember").First(&mi, in.MinistryID).Error; err == nil && mi.HeadMemberID != nil {
				ids = append(ids, *mi.HeadMemberID)
			}
		}
		if strings.ToLower(in.Target) == "members" || strings.ToLower(in.Target) == "all" {
			var ms []Member
			db.Select("id").Where("ministry_id = ?", in.MinistryID).Find(&ms)
			for _, m := range ms {
				ids = append(ids, m.ID)
			}
		}
		// personalize per member
		var ms []Member
		db.Find(&ms, ids)
		sent := 0
		for _, m := range ms {
			nums := collectMemberNumbers(db, []uint{m.ID})
			if len(nums) == 0 {
				continue
			}
			msg := personalizeMemberMessage(db, m, in.Message)
			if err := sendSMSViaMnotify(nums, msg); err == nil {
				sent += len(nums)
			}
		}
		c.JSON(200, gin.H{"sent": sent})
	}
}

func SendSMSPastors(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Message string `json:"message"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var users []User
		db.Where("role = ? AND phone IS NOT NULL", "pastor").Find(&users)
		if len(users) == 0 {
			c.JSON(400, gin.H{"error": "no pastors with phone"})
			return
		}
		sent := 0
		for _, u := range users {
			if u.Phone == nil || *u.Phone == "" {
				continue
			}
			if f, ok := formatGH(*u.Phone); ok {
				msg := personalizePastorMessage(u, in.Message)
				if err := sendSMSViaMnotify([]string{f}, msg); err == nil {
					sent++
				}
			}
		}
		c.JSON(200, gin.H{"sent": sent})
	}
}

func SendSMSAllMembers(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Message string `json:"message"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var ms []Member
		db.Where("active = ?", true).Find(&ms)
		sent := 0
		for _, m := range ms {
			nums := collectMemberNumbers(db, []uint{m.ID})
			if len(nums) == 0 {
				continue
			}
			msg := personalizeMemberMessage(db, m, in.Message)
			if err := sendSMSViaMnotify(nums, msg); err == nil {
				sent += len(nums)
			}
		}
		c.JSON(200, gin.H{"sent": sent})
	}
}
func ExportTransactions(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) { exportCSV(c, db, "transactions") }
}
func ExportExpenses(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) { exportCSV(c, db, "expenses") }
}
func ExportFundRequests(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) { exportCSV(c, db, "fund_requests") }
}

func exportCSV(c *gin.Context, db *gorm.DB, table string) {
	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename="+table+".csv")
	rows, err := db.Table(table).Rows()
	if err != nil {
		c.String(500, err.Error())
		return
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	// write header
	c.Writer.Write([]byte(strings.Join(cols, ",") + "\n"))
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		parts := make([]string, len(cols))
		for i, v := range vals {
			if v == nil {
				parts[i] = ""
			} else {
				parts[i] = fmt.Sprintf("%v", v)
			}
		}
		c.Writer.Write([]byte(strings.Join(parts, ",") + "\n"))
	}
}

// Announcements
func ListAnnouncements(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db.Model(&Announcement{})
		active := c.Query("active")
		if active == "" || active == "1" || strings.ToLower(active) == "true" {
			now := time.Now()
			q = q.Where("(publish_at IS NULL OR publish_at <= ?) AND (expire_at IS NULL OR expire_at >= ?)", now, now)
		}
		var items []Announcement
		q.Order("COALESCE(publish_at, created_at) desc").Find(&items)
		c.JSON(200, items)
	}
}

func CreateAnnouncement(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Title     string  `json:"title"`
			Message   string  `json:"message"`
			PublishAt *string `json:"publishAt"`
			ExpireAt  *string `json:"expireAt"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var pub, exp *time.Time
		if in.PublishAt != nil && *in.PublishAt != "" {
			if t, err := time.Parse(time.RFC3339, *in.PublishAt); err == nil {
				pub = &t
			}
		}
		if in.ExpireAt != nil && *in.ExpireAt != "" {
			if t, err := time.Parse(time.RFC3339, *in.ExpireAt); err == nil {
				exp = &t
			}
		}
		a := Announcement{Title: in.Title, Message: in.Message, PublishAt: pub, ExpireAt: exp}
		if err := db.Create(&a).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.JSON(201, a)
	}
}

func UpdateAnnouncement(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var in struct {
			Title     *string `json:"title"`
			Message   *string `json:"message"`
			PublishAt *string `json:"publishAt"`
			ExpireAt  *string `json:"expireAt"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		updates := map[string]any{}
		if in.Title != nil {
			updates["title"] = *in.Title
		}
		if in.Message != nil {
			updates["message"] = *in.Message
		}
		if in.PublishAt != nil {
			if *in.PublishAt == "" {
				updates["publish_at"] = nil
			} else if t, err := time.Parse(time.RFC3339, *in.PublishAt); err == nil {
				updates["publish_at"] = t
			}
		}
		if in.ExpireAt != nil {
			if *in.ExpireAt == "" {
				updates["expire_at"] = nil
			} else if t, err := time.Parse(time.RFC3339, *in.ExpireAt); err == nil {
				updates["expire_at"] = t
			}
		}
		if err := db.Model(&Announcement{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var out Announcement
		db.First(&out, id)
		c.JSON(200, out)
	}
}

func DeleteAnnouncement(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := db.Delete(&Announcement{}, id).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.Status(204)
	}
}

// Archives
func ListArchives(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := db.Preload("Member").Preload("SecondaryMember").Model(&ArchiveItem{})
		if v := c.Query("type"); v != "" {
			q = q.Where("type = ?", v)
		}
		var items []ArchiveItem
		q.Order("date desc").Find(&items)
		c.JSON(200, items)
	}
}

func CreateArchive(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in struct {
			Type              string  `json:"type"`
			Title             string  `json:"title"`
			Date              string  `json:"date"`
			Description       *string `json:"description"`
			MemberID          *uint   `json:"memberId"`
			SecondaryMemberID *uint   `json:"secondaryMemberId"`
			OtherPersonName   *string `json:"otherPersonName"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		d, err := time.Parse("2006-01-02", in.Date)
		if err != nil {
			c.JSON(400, gin.H{"error": "invalid date"})
			return
		}
		a := ArchiveItem{Type: in.Type, Title: in.Title, Date: d, Description: in.Description, MemberID: in.MemberID, SecondaryMemberID: in.SecondaryMemberID, OtherPersonName: in.OtherPersonName}
		if err := db.Create(&a).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		db.Preload("Member").Preload("SecondaryMember").First(&a, a.ID)
		c.JSON(201, a)
	}
}

func UpdateArchive(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var in struct {
			Type              *string `json:"type"`
			Title             *string `json:"title"`
			Date              *string `json:"date"`
			Description       *string `json:"description"`
			MemberID          *uint   `json:"memberId"`
			SecondaryMemberID *uint   `json:"secondaryMemberId"`
			OtherPersonName   *string `json:"otherPersonName"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		updates := map[string]any{}
		if in.Type != nil {
			updates["type"] = *in.Type
		}
		if in.Title != nil {
			updates["title"] = *in.Title
		}
		if in.Date != nil {
			if *in.Date == "" {
				updates["date"] = nil
			} else if t, err := time.Parse("2006-01-02", *in.Date); err == nil {
				updates["date"] = t
			}
		}
		if in.Description != nil {
			updates["description"] = in.Description
		}
		if in.MemberID != nil {
			updates["member_id"] = in.MemberID
		}
		if in.SecondaryMemberID != nil {
			updates["secondary_member_id"] = in.SecondaryMemberID
		}
		if in.OtherPersonName != nil {
			updates["other_person_name"] = in.OtherPersonName
		}
		if err := db.Model(&ArchiveItem{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var out ArchiveItem
		db.Preload("Member").Preload("SecondaryMember").First(&out, id)
		c.JSON(200, out)
	}
}

func DeleteArchive(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := db.Delete(&ArchiveItem{}, id).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		c.Status(204)
	}
}

// Portal endpoints (member self-service)
func PortalMe(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := c.MustGet("user").(User)
		out := gin.H{"user": gin.H{"id": u.ID, "username": u.Username, "role": u.Role, "email": u.Email, "phone": u.Phone}}
		if strings.ToLower(u.Role) == "member" {
			var m Member
			if err := db.Preload("Ministry").Preload("AssignedPastor").Where("user_id = ?", u.ID).First(&m).Error; err == nil {
				out["member"] = m
			} else {
				out["member"] = nil
			}
		}
		c.JSON(200, out)
	}
}

func PortalGetProfile(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := c.MustGet("user").(User)
		if strings.ToLower(u.Role) != "member" {
			c.JSON(403, gin.H{"error": "forbidden"})
			return
		}
		var m Member
		if err := db.Where("user_id = ?", u.ID).First(&m).Error; err != nil {
			c.JSON(404, gin.H{"error": "profile not found"})
			return
		}
		c.JSON(200, m)
	}
}

func PortalUpdateProfile(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := c.MustGet("user").(User)
		if strings.ToLower(u.Role) != "member" {
			c.JSON(403, gin.H{"error": "forbidden"})
			return
		}
		var m Member
		if err := db.Where("user_id = ?", u.ID).First(&m).Error; err != nil {
			c.JSON(404, gin.H{"error": "profile not found"})
			return
		}
		var in struct {
			Phone         *string `json:"phone"`
			AltPhone      *string `json:"altPhone"`
			Email         *string `json:"email"`
			Address       *string `json:"address"`
			City          *string `json:"city"`
			Area          *string `json:"area"`
			Landmark      *string `json:"landmark"`
			MaritalStatus *string `json:"maritalStatus"`
			SpouseName    *string `json:"spouseName"`
			ChildrenCount *int    `json:"childrenCount"`
			Occupation    *string `json:"occupation"`
			Employer      *string `json:"employer"`
			Notes         *string `json:"notes"`
		}
		if err := c.BindJSON(&in); err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		updates := map[string]any{}
		if in.Phone != nil {
			updates["phone"] = in.Phone
		}
		if in.AltPhone != nil {
			updates["alt_phone"] = in.AltPhone
		}
		if in.Email != nil {
			updates["email"] = in.Email
		}
		if in.Address != nil {
			updates["address"] = in.Address
		}
		if in.City != nil {
			updates["city"] = in.City
		}
		if in.Area != nil {
			updates["area"] = in.Area
		}
		if in.Landmark != nil {
			updates["landmark"] = in.Landmark
		}
		if in.MaritalStatus != nil {
			updates["marital_status"] = in.MaritalStatus
		}
		if in.SpouseName != nil {
			updates["spouse_name"] = in.SpouseName
		}
		if in.ChildrenCount != nil {
			updates["children_count"] = in.ChildrenCount
		}
		if in.Occupation != nil {
			updates["occupation"] = in.Occupation
		}
		if in.Employer != nil {
			updates["employer"] = in.Employer
		}
		if in.Notes != nil {
			updates["notes"] = in.Notes
		}
		if err := db.Model(&Member{}).Where("id = ?", m.ID).Updates(updates).Error; err != nil {
			c.JSON(400, gin.H{"error": err.Error()})
			return
		}
		var out Member
		db.Preload("Ministry").Preload("AssignedPastor").First(&out, m.ID)
		c.JSON(200, out)
	}
}

func PortalListTithes(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := c.MustGet("user").(User)
		if strings.ToLower(u.Role) != "member" {
			c.JSON(403, gin.H{"error": "forbidden"})
			return
		}
		var m Member
		if err := db.Where("user_id = ?", u.ID).First(&m).Error; err != nil {
			c.JSON(404, gin.H{"error": "profile not found"})
			return
		}
		var items []Transaction
		db.Where("member_id = ? AND type = ?", m.ID, "tithe").Order("date desc").Find(&items)
		c.JSON(200, items)
	}
}

// Devotions feed (text-only)
type DevotionOut struct {
    ID         uint      `json:"id"`
    Content    string    `json:"content"`
    CreatedAt  time.Time `json:"createdAt"`
    AuthorID   uint      `json:"authorId"`
    AuthorName string    `json:"authorName"`
    Likes      int64     `json:"likes"`
    Comments   int64     `json:"comments"`
    LikedByMe  bool      `json:"likedByMe"`
}

func PortalCreateDevotion(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        // Only members can post
        if strings.ToLower(u.Role) != "member" { c.JSON(403, gin.H{"error":"forbidden"}); return }
        var in struct{ Content string `json:"content"`; ParentID *uint `json:"parentId"` }
        if err := c.BindJSON(&in); err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
        content := strings.TrimSpace(in.Content)
        if content == "" { c.JSON(400, gin.H{"error": "content required"}); return }
        if len(content) > 2000 { c.JSON(400, gin.H{"error": "content too long"}); return }
        if in.ParentID != nil {
            var pp DevotionPost
            if err := db.First(&pp, *in.ParentID).Error; err != nil { c.JSON(400, gin.H{"error": "parent not found"}); return }
        }
        p := DevotionPost{UserID: u.ID, Content: content, ParentID: in.ParentID}
        if err := db.Create(&p).Error; err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
        c.JSON(201, gin.H{"id": p.ID, "content": p.Content, "createdAt": p.CreatedAt})
    }
}

func PortalListDevotions(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        limit := 20
        if v := c.Query("limit"); v != "" { if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 { limit = n } }
        var posts []DevotionPost
        q := db.Order("created_at desc").Limit(limit)
        if pid := c.Query("parentId"); pid != "" {
            q = q.Where("parent_id = ?", pid)
        } else {
            q = q.Where("parent_id IS NULL")
        }
        if before := c.Query("beforeId"); before != "" {
            if id, err := strconv.Atoi(before); err == nil { q = q.Where("id < ?", id) }
        }
        q.Find(&posts)
        if len(posts) == 0 { c.JSON(200, []DevotionOut{}); return }
        uids := make([]uint, 0, len(posts))
        pids := make([]uint, 0, len(posts))
        for _, p := range posts { uids = append(uids, p.UserID); pids = append(pids, p.ID) }
        var ms []Member
        db.Where("user_id IN ?", uids).Find(&ms)
        nameByUser := map[uint]string{}
        for _, m := range ms { if m.UserID != nil { nameByUser[*m.UserID] = strings.TrimSpace(m.FirstName + " " + m.LastName) } }
        type CountRow struct{ PostID uint; C int64 }
        var lrows []CountRow
        db.Model(&DevotionLike{}).Select("post_id, COUNT(*) as c").Where("post_id IN ?", pids).Group("post_id").Scan(&lrows)
        likeCount := map[uint]int64{}
        for _, r := range lrows { likeCount[r.PostID] = r.C }
        var crows []CountRow
        db.Model(&DevotionComment{}).Select("post_id, COUNT(*) as c").Where("post_id IN ?", pids).Group("post_id").Scan(&crows)
        commentCount := map[uint]int64{}
        for _, r := range crows { commentCount[r.PostID] = r.C }
        var mylikes []DevotionLike
        if len(pids) > 0 {
            db.Where("user_id = ? AND post_id IN ?", u.ID, pids).Find(&mylikes)
        }
        likedSet := map[uint]struct{}{}
        for _, l := range mylikes { likedSet[l.PostID] = struct{}{} }
        out := make([]DevotionOut, 0, len(posts))
        for _, p := range posts {
            name := nameByUser[p.UserID]
            if name == "" { name = "Member" }
            _, liked := likedSet[p.ID]
            out = append(out, DevotionOut{ID: p.ID, Content: p.Content, CreatedAt: p.CreatedAt, AuthorID: p.UserID, AuthorName: name, Likes: likeCount[p.ID], Comments: commentCount[p.ID], LikedByMe: liked})
        }
        c.JSON(200, out)
    }
}

func PortalLikeDevotion(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        id := c.Param("id")
        var cnt int64
        db.Model(&DevotionLike{}).Where("post_id = ? AND user_id = ?", id, u.ID).Count(&cnt)
        if cnt > 0 { c.Status(204); return }
        l := DevotionLike{PostID: parseUint(id), UserID: u.ID}
        _ = db.Create(&l).Error
        c.Status(204)
    }
}

func PortalUnlikeDevotion(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        id := c.Param("id")
        _ = db.Where("post_id = ? AND user_id = ?", id, u.ID).Delete(&DevotionLike{}).Error
        c.Status(204)
    }
}

func PortalAddComment(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        pid := parseUint(c.Param("id"))
        var in struct{ Content string `json:"content"` }
        if err := c.BindJSON(&in); err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
        content := strings.TrimSpace(in.Content)
        if content == "" { c.JSON(400, gin.H{"error": "content required"}); return }
        if len(content) > 1000 { c.JSON(400, gin.H{"error": "content too long"}); return }
        cm := DevotionComment{PostID: pid, UserID: u.ID, Content: content}
        if err := db.Create(&cm).Error; err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
        c.JSON(201, cm)
    }
}

func PortalListComments(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        pid := c.Param("id")
        var cms []DevotionComment
        db.Where("post_id = ?", pid).Order("created_at asc").Find(&cms)
        // Collect ids for like counts and likedByMe and author names
        ids := make([]uint, 0, len(cms))
        uids := make([]uint, 0, len(cms))
        for _, cm := range cms { ids = append(ids, cm.ID); uids = append(uids, cm.UserID) }
        type CountRow struct{ CommentID uint; C int64 }
        var rows []CountRow
        if len(ids) > 0 {
            db.Model(&DevotionCommentLike{}).Select("comment_id, COUNT(*) as c").Where("comment_id IN ?", ids).Group("comment_id").Scan(&rows)
        }
        likeCount := map[uint]int64{}
        for _, r := range rows { likeCount[r.CommentID] = r.C }
        var mylikes []DevotionCommentLike
        if len(ids) > 0 {
            db.Where("user_id = ? AND comment_id IN ?", u.ID, ids).Find(&mylikes)
        }
        likedSet := map[uint]struct{}{}
        for _, l := range mylikes { likedSet[l.CommentID] = struct{}{} }
        // Author names
        var ms []Member
        if len(uids) > 0 {
            db.Where("user_id IN ?", uids).Find(&ms)
        }
        nameByUser := map[uint]string{}
        for _, m := range ms { if m.UserID != nil { nameByUser[*m.UserID] = strings.TrimSpace(m.FirstName + " " + m.LastName) } }
        // Build output with likes info
        type DevotionCommentOut struct { ID uint `json:"id"`; PostID uint `json:"postId"`; UserID uint `json:"userId"`; AuthorName string `json:"authorName"`; Content string `json:"content"`; CreatedAt time.Time `json:"createdAt"`; Likes int64 `json:"likes"`; LikedByMe bool `json:"likedByMe"` }
        out := make([]DevotionCommentOut, 0, len(cms))
        for _, cm := range cms {
            _, liked := likedSet[cm.ID]
            name := nameByUser[cm.UserID]
            if name == "" { name = "Member" }
            out = append(out, DevotionCommentOut{ID: cm.ID, PostID: cm.PostID, UserID: cm.UserID, AuthorName: name, Content: cm.Content, CreatedAt: cm.CreatedAt, Likes: likeCount[cm.ID], LikedByMe: liked})
        }
        c.JSON(200, out)
    }
}

func PortalDeleteDevotion(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        id := c.Param("id")
        // Load the post to verify ownership
        var p DevotionPost
        if err := db.First(&p, id).Error; err != nil { c.JSON(404, gin.H{"error": "post not found"}); return }
        // Allow if admin/superadmin or owner
        role := strings.ToLower(u.Role)
        if !(role == "superadmin" || role == "admin" || p.UserID == u.ID) {
            c.JSON(403, gin.H{"error": "forbidden"}); return
        }
        // Collect post IDs: the post and its direct replies
        ids := []uint{p.ID}
        var replies []DevotionPost
        db.Select("id").Where("parent_id = ?", p.ID).Find(&replies)
        for _, r := range replies { ids = append(ids, r.ID) }
        // Delete likes on these posts
        _ = db.Where("post_id IN ?", ids).Delete(&DevotionLike{}).Error
        // Delete comments and their likes for these posts
        var cms []DevotionComment
        db.Select("id").Where("post_id IN ?", ids).Find(&cms)
        cids := make([]uint, 0, len(cms))
        for _, cm := range cms { cids = append(cids, cm.ID) }
        if len(cids) > 0 {
            _ = db.Where("comment_id IN ?", cids).Delete(&DevotionCommentLike{}).Error
        }
        _ = db.Where("post_id IN ?", ids).Delete(&DevotionComment{}).Error
        // Finally delete the posts
        if err := db.Where("id IN ?", ids).Delete(&DevotionPost{}).Error; err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
        c.Status(204)
    }
}

func parseUint(s string) uint { i, _ := strconv.Atoi(s); if i < 0 { i = 0 }; return uint(i) }

// Like/unlike a comment
func PortalLikeComment(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        id := c.Param("id")
        var cnt int64
        db.Model(&DevotionCommentLike{}).Where("comment_id = ? AND user_id = ?", id, u.ID).Count(&cnt)
        if cnt > 0 { c.Status(204); return }
        l := DevotionCommentLike{CommentID: parseUint(id), UserID: u.ID}
        _ = db.Create(&l).Error
        c.Status(204)
    }
}

func PortalUnlikeComment(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        u := c.MustGet("user").(User)
        id := c.Param("id")
        _ = db.Where("comment_id = ? AND user_id = ?", id, u.ID).Delete(&DevotionCommentLike{}).Error
        c.Status(204)
    }
}
