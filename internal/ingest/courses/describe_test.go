package courses

import (
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/dict/skilltag"
)

// A course catalogue is mostly not about software, so a skill spelled like an everyday or a
// scientific word counts only beside a sign of its software sense. The texts are cut from
// real Coursera and MIT descriptions.
func TestDescribeHomonymSkills(t *testing.T) {
	for name, tc := range map[string]struct {
		title, description, skill string
		want                      bool
	}{
		"physics":          {"Classical Mechanics", "Force, momentum, torque, and angular momentum.", "angular", false},
		"web framework":    {"Angular Foundation", "Build a web application with TypeScript.", "angular", true},
		"french view":      {"Economie du sol", "Le point de vue du propriétaire, avec Python.", "vue", false},
		"vue framework":    {"Fundamentals of VueJS", "A progressive JavaScript framework.", "vue", true},
		"heart rhythm":     {"ECG Interpretation", "Atrial flutter and ventricular fibrillation.", "flutter", false},
		"flutter apps":     {"Flutter Basics", "Build mobile apps in Dart.", "flutter", true},
		"city planning":    {"Planning Studio", "For the Master in City Planning (MCP) program; GIS in Python.", "mcp", false},
		"context protocol": {"Agents", "Connect tools through MCP servers with Claude.", "mcp", true},
		"ignition":         {"Engines", "Combustion in a spark ignition engine, modelled in Python.", "spark", false},
		"apache spark":     {"Data Engineering", "Batch processing with Hadoop and Spark.", "spark", true},
		"auto plants":      {"Industry", "From investment banks to auto assembly plants, analysed with Python.", "assembly", false},
		"genome":           {"Genomics", "Genome sequencing, assembly, and annotation with Python.", "assembly", false},
		"machine code":     {"Operating Systems", "A small operating system in C++, with some x86 assembly.", "assembly", true},
		"an idea":          {"Law", "We explore the notion that privacy needs security, with Python.", "notion", false},
		"an idea in title": {"The Notion of Space", "A seminar on architecture and SQL.", "notion", false},
		"the product":      {"Notion for Beginners", "Build dashboards and databases with SQL.", "notion", true},
		"a term":           {"Television", "Taught in the Spring 2003 term; uses Python.", "spring", false},
		"the framework":    {"Building HTTP APIs with Spring", "Write a REST service in Java.", "spring", true},
		"spring boot":      {"Backend", "A Spring Boot service over PostgreSQL.", "spring", true},
		"reacting bodies":  {"Mechanics", "How bodies react to forces: angular momentum, with Python.", "angular", false},
		// Real courses a first, narrower rule lost.
		"compared":       {"Front-End Frameworks", "Compare React, Angular and Vue.", "angular", true},
		"directives":     {"Master Angular directives", "Write your own.", "angular", true},
		"flutter lab":    {"Flutter Qwik Start", "Start with the Flutter template and use hot reload.", "flutter", true},
		"flutter titled": {"Getting started with Flutter Development", "A lab in the Google Cloud console.", "flutter", true},
		"mcp in Spanish": {"Gemini CLI", "Los servidores de MCP, con IA.", "mcp", true},
		"spark on a lab": {"Update a Cluster", "Run a simple Spark job in the Dataproc cluster.", "spark", true},
		"spark sql":      {"Transform Data", "Differences between ANSI-SQL and Spark-SQL.", "spark", true},
		"pet clinic":     {"Jenkins", "A delivery pipeline for a Spring Pet Clinic application with Docker.", "spring", true},
		"angular and co": {"Offline-First Apps", "Create apps using Angular, Ionic, PouchDB and CouchDB.", "angular", true},
	} {
		// A "not tagged" case proves something only if the dictionary alone would tag it.
		if !tc.want && !slices.Contains(skilltag.Parse(tc.title+". "+tc.description), tc.skill) {
			t.Logf("%s: the dictionary alone does not tag %q", name, tc.skill)
		}
		c := Course{Title: tc.title}
		c.describe(tc.description)
		if got := slices.Contains(c.Skills, tc.skill); got != tc.want {
			t.Errorf("%s: %q tagged = %v (skills %v)", name, tc.skill, got, c.Skills)
		}
	}
}

func TestDescribeWritesPlainText(t *testing.T) {
	c := Course{Title: "T"}
	c.describe("## Course Introduction\n\n**What you'll learn:**\n\n- **Planning:** read [the guide](https://example.com/a(b)#x) " +
		"to *prove* it.***\\n\\nRun `go test`, 2 * 3 &rarr; 6.\n__________\n* Bullet&nbsp;two <em>here</em>")
	want := "Course Introduction What you'll learn: Planning: read the guide to prove it. Run go test, 2 * 3 → 6. Bullet two here"
	if c.Summary != want {
		t.Errorf("summary:\n got %q\nwant %q", c.Summary, want)
	}
	if strings.Contains(c.Summary, "example.com") {
		t.Errorf("link kept: %q", c.Summary)
	}
}

// A course counts towards a certification it names, by title or by description.
func TestDescribeReadsTheCertificationsACourseNames(t *testing.T) {
	c := Course{Title: "CISSP Domain 3"}
	c.describe("<p>Through the lens of the <b>CompTIA Security+</b> (SY0-701) exam, after _AZ-900_.</p>")
	if want := []string{"azure-fundamentals", "cissp", "comptia-security-plus"}; !slices.Equal(c.Certifications, want) {
		t.Errorf("certifications: %v, want %v", c.Certifications, want)
	}
}
