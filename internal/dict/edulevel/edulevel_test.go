package edulevel

import "testing"

func TestForRequirement(t *testing.T) {
	cases := []struct{ name, desc, want string }{
		{"unstated", "Strong coding skills required.", ""},
		{"bachelor", "Bachelor's degree in CS or equivalent.", "bachelor"},
		{"bsc abbrev", "BSc in Computer Science required.", "bachelor"},
		{"master", "A Master's degree is required.", "master"},
		{"mba", "An MBA is required.", "master"},
		{"phd", "PhD in Machine Learning required.", "phd"},
		{"phd dotted", "Ph.D. or equivalent research experience.", "phd"},
		{"the lowest alternative wins", "Bachelor's or PhD in a quantitative field.", "bachelor"},
		{"bachelor or master", "You are currently pursuing or have completed a Bachelor's or Master's degree in Business.", "bachelor"},
		{"the higher named first", "Master's or Bachelor's degree in Economics.", "bachelor"},
		{"slashed alternatives", "Bachelors/Masters degree in Computer Science.", "bachelor"},
		{"abbreviated alternatives", "A BSc or MSc in Biochemistry.", "bachelor"},
		{"master or phd", "MSc or PhD in Machine Learning.", "master"},
		{"a ladder of degree and years", "Bachelor's degree and 5+ years; or Master's degree and 3+ years; or PhD.", "bachelor"},
		{"bare bachelor beside a master's", "Bachelor or Master's degree in Finance.", "bachelor"},
		{"bachelor of science", "Bachelor of Science in a STEM field.", "bachelor"},
		{"html-escaped apostrophe", "Bachelor&#39;s or Master&#39;s degree.", "bachelor"},
		{"undergraduate or graduate degree", "Undergraduate or graduate degree in Computer Science.", "bachelor"},
		{"undergraduate students are not a requirement", "You will advise undergraduate students.", ""},
		{"bachelor students beside a master's", "A Master's degree is required. You will supervise bachelor students.", "master"},
		{"a list of students beside a phd", "PhD in Physics required. Mentor PhD, master’s, and/or bachelor’s students.", "phd"},
		{"a thesis is not a requirement", "Write your Bachelor's or Master's thesis with us.", ""},
		{"bachelor-level is not a degree", "A Master's degree and bachelor-level statistics.", "master"},
		{"bachelor level degree", "Bachelor level degree in IT, Economics, or an equivalent field.", "bachelor"},
		{"bachelor or graduate degree", "Possession of a Bachelor or Graduate degree in a technical field.", "bachelor"},
		{"slashed in brackets", "Degree (Bachelor/Master) in computer science.", "bachelor"},
		{"a comma list", "Bachelor, Master, or Doctorate in Physical Therapy.", "bachelor"},
		{"bare master before a doctorate", "Master or PhD in Physics.", "master"},
		{"scrum master beside another role", "Scrum master or product owner experience.", ""},
		{"both required together", "Both a Bachelor's degree and a Master's degree are required.", "master"},
		{"a plus-joined pair", "You possess a Bachelor's degree + official Master's degree in Biology.", "master"},
		{"html-escaped master's", "Master&#39;s degree required.", "master"},
		{"both with a doctorate", "Both a Master's degree and a Doctorate are required.", "phd"},
		{"both with a bare master degree", "Both a Bachelor's degree and a Master degree are required.", "master"},
		{"a plus with a graduate degree", "Bachelor's degree + graduate degree required.", "master"},
		{"a plus beside an alternative", "Bachelor's degree + experience or Master's degree required.", "bachelor"},
		{"a negated lower degree", "Master's degree required. We do not require a Bachelor's degree.", "master"},
		{"a negated degree alone", "You don't need a bachelor's degree for this role.", ""},
		{"a negated list", "We do not require a bachelor's or master's degree.", ""},
		{"a negated list with degree words", "We do not require a bachelor's degree or a master's degree.", ""},
		{"a negated comma list", "We do not require a bachelor's, master's or PhD.", ""},
		{"a degree-first negation", "Master's degree required. A bachelor's degree is not a requirement.", "master"},
		{"a degree-first negation alone", "A Bachelor's degree is not a requirement for this role.", ""},
		{"a degree-first negation of a dotted abbreviation", "Master's degree required. A B.Sc. is not a requirement.", "master"},
		{"two lines are not a list", "Master's degree\nBachelor's degree is not a requirement.", "master"},
		{"a required degree before a student sentence", "We require a PhD. Students will work with the team.", "phd"},
		{"dotted student degrees", "PhD required. You will mentor M.Sc. students.", "phd"},
		{"bachelor degree no apostrophe", "A bachelor degree in CS is required.", "bachelor"},
		{"typographic apostrophe", "Bachelor’s degree required.", "bachelor"},
		{"typographic apostrophe, master", "Master’s degree required.", "master"},
		{"explicit none", "No degree required for this role.", "none"},
		{"degree word alone not enough", "This is a degree of difficulty.", ""},
		{"MS Office is not a master's", "Proficiency in MS Office and MS SQL Server.", ""},
		{"scrum master is not a degree", "Experienced scrum master leading the team.", ""},
		{"bare BS is not bachelor", "This role involves a lot of bs paperwork.", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ForRequirement(c.desc); got != c.want {
				t.Errorf("ForRequirement(%q) = %q, want %q", c.desc, got, c.want)
			}
		})
	}
}

func TestForDegree(t *testing.T) {
	cases := []struct{ name, degree, want string }{
		{"bsc", "BSc", "bachelor"},
		{"bsc dotted", "B.Sc.", "bachelor"},
		{"bare bs", "BS", "bachelor"},
		{"bachelor of science", "Bachelor of Science in Computer Science", "bachelor"},
		{"msc", "MSc", "master"},
		{"msc dotted", "M.Sc.", "master"},
		{"bare ms", "MS", "master"},
		{"mba", "MBA", "master"},
		{"master of x", "Master of Business Administration", "master"},
		{"phd", "PhD", "phd"},
		{"phd dotted", "Ph.D.", "phd"},
		{"doctorate", "Doctorate in Physics", "phd"},
		{"phd beats bachelor", "BSc, PhD in Physics", "phd"},
		{"unresolved certificate", "Certificate in Project Management", ""},
		{"unresolved diploma", "Diploma", ""},
		{"unresolved empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ForDegree(c.degree); got != c.want {
				t.Errorf("ForDegree(%q) = %q, want %q", c.degree, got, c.want)
			}
		})
	}
}
