package jobfacts

import (
	"fmt"
	"testing"
)

func TestHoursPerWeek(t *testing.T) {
	const none = -1
	cases := []struct {
		name, title, desc string
		min, max          int // none = nil
	}{
		// Stated weekly hours.
		{"single", "", "This role is 20 hours per week.", 20, 20},
		{"learning job title", "Machine Learning Engineer (20 hrs/week)", "Work 40 hours per week.", 20, 20},
		{"training job title", "Training Coordinator (20 hrs/week)", "", 20, 20},
		{"training allowance before figure", "", "Training allowance of 4 hours per week. Work 40 hours per week.", 40, 40},
		{"range hyphen", "", "Schedule: 10-20 hrs/week, flexible.", 10, 20},
		{"range en dash", "", "Expect 10–20 hours a week.", 10, 20},
		{"range to", "", "Roughly 15 to 25 hours per week.", 15, 25},
		{"between and", "", "You will work between 10 and 20 hours per week.", 10, 20},
		{"ceiling", "", "Up to 30 hours a week, remote.", none, 30},
		{"ceiling less than", "", "These positions will work less than 28 hours per week.", none, 28},
		{"floor at least", "", "Availability of at least 20 hours per week is required.", 20, none},
		{"floor minimum", "", "A minimum of 16 hours per week.", 16, none},
		{"floor plus", "", "Part-time (20+ hours per week, Monday to Friday).", 20, none},
		{"h slash week", "", "Part-time, 20h/week.", 20, 20},
		{"wk", "", "Commitment: 12 hrs/wk.", 12, 12},
		{"weekly", "", "About 25 hours weekly.", 25, 25},
		{"decimal widens", "", "Full time, 37.5 hours per week.", 37, 38},
		{"decimal comma", "", "Vollzeit (37,5 Stunden pro Woche)", 37, 38},
		{"full time 40", "", "Full-time, 40 hours per week.", 40, 40},
		{"hour work week", "", "A 45-hour work week with availability across shifts.", 45, 45},
		{"hour week", "", "Flexible 35-hour week.", 35, 35},
		{"workweek", "", "We run a 32-hour workweek.", 32, 32},
		{"label", "", "Working hours per week: 39\nContract type: permanent", 39, 39},
		{"label range", "", "Hours per week: 20-25", 20, 25},
		{"label range past the cap", "", "Weekly hours: 20-100", none, none},
		{"qualifier needs a word start", "", "Admin 20 hours per week", 20, 20},
		{"html inline only", "", "<span>Overtime of up to\n10 hours per week.</span> <strong>Work 40 hours per week.</strong>", 40, 40},
		{"label after fte figure", "", "FTE/Scheduled Weekly Hours:\n\n1.00 / 40 / 1st shift", none, none},
		{"label training hours", "", "Weekly hours: 4 training hours per week. Work 40 hours per week.", 40, 40},
		{"html source newline inside a paragraph", "", "<p>Overtime of up to\n10 hours per week.</p><p>Work 40 hours per week.</p>", 40, 40},
		{"label then a training line", "", "Weekly hours: 20\nTraining provided", 20, 20},
		{"label then a training paragraph", "", "<p>Weekly hours: 20</p><p>Training provided</p>", 20, 20},
		{"html pre keeps its lines", "", "<p>Benefits</p><pre>Overtime paid\n20 hours per week</pre>", 20, 20},
		{"html pre leaves other paragraphs joined", "", "<p>Overtime of up to\n10 hours per week.</p><pre>Work 40 hours per week.</pre><p>Benefits</p>", 40, 40},
		{"html figure wrapped in a paragraph", "", "<p>Work 20 hours\nper week.</p>", 20, 20},
		{"label counts days", "", "This opportunity offers weekly hours of minimum 2 days per week.", none, none},
		{"label ceiling", "", "Weekly hours: up to 30", none, 30},
		{"title wins", "Part-Time Support Agent (20 hrs/week)", "Full-time 40 hours per week roles also open.", 20, 20},
		{"first statement wins", "", "This is a 30 hours per week role. Some weeks reach 35 hours per week.", 30, 30},
		{"overtime then schedule", "", "Overtime of up to 10 hours per week may apply.\nThis is a 20 hours per week role.", 20, 20},
		{"overtime on the line before", "", "<ul><li>Overtime paid</li><li>20 hours per week</li></ul>", 20, 20},
		{"overtime on the plain-text line before", "", "Overtime paid\n20 hours per week", 20, 20},
		{"label floor plus", "", "Hours per week: 20+", 20, none},
		{"de wochenstunden ceiling", "", "Minijob mit bis zu 20 Wochenstunden", none, 20},
		{"de wochenstunden floor", "", "Teilzeit mit mindestens 20 Wochenstunden", 20, none},
		{"hour week ceiling", "", "Flexible schedule, up to 30-hour week.", none, 30},
		{"paid training allowance then schedule", "", "Full-time with 4 hours per week of paid training. Work 40 hours per week.", 40, 40},
		{"unpaid side projects allowance", "", "Spend 5 hours per week on unpaid side projects. This is a 20 hours per week role.", 20, 20},
		{"label repeating the unit then training", "", "Weekly hours: 4 hours per week of training.", none, none},
		{"overtime in parentheses after", "", "Available to work 45 hours a week (overtime available).", 45, 45},
		{"html", "", "<p>Hours: <strong>20 hours per week</strong></p>", 20, 20},
		{"pay beside hours", "", "Pay is $80/hr, flexible 5-20 hours per week.", 5, 20},
		// German.
		{"de std slash woche", "Menükurier in Teilzeit (18 Std./Woche)", "", 18, 18},
		{"de teilzeit std", "", "Teilzeit 20 Std./Woche", 20, 20},
		{"de stunden pro woche", "", "Vollzeit, 40 Stunden pro Woche", 40, 40},
		{"de bis range", "", "Voll- oder Teilzeit (30 bis 40 Stunden pro Woche)", 30, 40},
		{"de h woche", "", "Fachkraft für 15 h/Woche", 15, 15},
		{"de stunden woche compound", "", "Flexible Arbeitszeiten • 38-Stunden-Woche", 38, 38},
		{"de wochenstunden", "", "Stelle mit 20 Wochenstunden", 20, 20},
		{"de wochenarbeitszeit", "", "Wochenarbeitszeit: 39 Stunden", 39, 39},

		// Nothing weekly stated.
		{"part-time alone", "Part-time Barista", "This is a part-time role.", none, none},
		{"pay per hour", "", "Pay: $30/hour.", none, none},
		{"pay per hour words", "", "We pay $25 per hour.", none, none},
		{"per day", "", "You will work 8 hours per day.", none, none},
		{"per month", "", "Around 40 hours per month.", none, none},
		{"hours a day days a week", "", "8 hours a day, 5 days a week.", none, none},
		{"24 hours", "", "Support is available 24 hours.", none, none},
		{"24/7", "", "Our 24 hours a day, 7 days a week operation.", none, none},
		{"hours of operation", "", "Hours of operation: 9am to 5pm.", none, none},
		{"within 48 hours", "", "We reply within 48 hours.", none, none},
		{"shift", "", "Each 8-hour shift starts at 7am.", none, none},
		{"weekend", "", "Must work 10 hours weekend shifts.", none, none},
		{"absurd", "", "Our plant runs 168 hours per week.", none, none},
		{"zero", "", "0 hours per week guaranteed.", none, none},
		{"above cap", "", "Expect 90 hours per week.", none, none},
		{"reversed range", "", "20-10 hours per week.", none, none},
		{"thousands tail", "", "We logged 1,020 hours per week across teams.", none, none},
		{"price not figure", "", "Earn $20 hours per week bonus.", none, none},
		{"years", "", "5 years per week", none, none},
		{"overtime only", "", "Overtime of up to 10 hours per week may apply.", none, none},
		{"on-call only", "", "On-call duty about 5 hours per week.", none, none},
		{"training after", "", "Full-time role with 4 hours per week of training.", none, none},
		{"travel before", "", "Travel up to 10 hours per week between sites.", none, none},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotMin, gotMax := HoursPerWeek(c.title, c.desc)
			if show(gotMin) != fmt.Sprint(c.min) || show(gotMax) != fmt.Sprint(c.max) {
				t.Errorf("HoursPerWeek(%q, %q) = [%s, %s], want [%d, %d]",
					c.title, c.desc, show(gotMin), show(gotMax), c.min, c.max)
			}
		})
	}
}

func show(n *int) string {
	if n == nil {
		return "-1"
	}
	return fmt.Sprint(*n)
}
