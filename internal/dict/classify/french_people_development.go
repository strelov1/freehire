package classify

// frenchPeopleDevelopment is the French change, L&D and OD vocabulary, filed as the
// English titles are. It leads the French table (frenchCategoryTable), so it is read
// before the business developer's "chargé de développement" and the teacher's
// "formateur". The ITIL change desk writes "gestion des changements" and is no alias;
// an ITIL-qualified singular title goes to devops, climate change to the
// sustainability seat, as in English.
var frenchPeopleDevelopment = []aliasEntry{
	{"changement climatique", "occupational_safety"},
	{"gestion du changement itil", "devops"},
	{"gestion du changement (itil)", "devops"},
	{"itil gestion du changement", "devops"},
	{"itil en gestion du changement", "devops"},
	{"conduite du changement", "project_management"},
	{"accompagnement du changement", "project_management"},
	{"accompagnement au changement", "project_management"},
	{"gestion du changement", "project_management"},
	{"developpement organisationnel", "hr"},
	{"responsable formation", "hr"},
	{"responsable de formation", "hr"},
	{"responsable de la formation", "hr"},
	{"charge de formation", "hr"},
	{"formateur interne", "hr"},
	{"ingenieur pedagogique", "technical_writing"}, // the instructional designer
}
