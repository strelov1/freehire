package sources

import (
	"strings"
	"testing"
)

// TestProviderMarkers holds every registered adapter to its line in providerMarkers. The pipeline
// and the sweep read an adapter's markers by type assertion, so a marker added or lost by accident
// compiles, and then closes live postings or keeps dead ones open. A line holds the exact set, so
// what an adapter must NOT claim (a capped listing is no fullBoardListing) fails here too.
func TestProviderMarkers(t *testing.T) {
	want := map[string]string{}
	for line := range strings.Lines(strings.TrimSpace(providerMarkers)) {
		name, markers, _ := strings.Cut(strings.TrimSpace(line), " ")
		want[name] = markers
	}
	for _, m := range whatjobsMarkets {
		want[m.provider] = "aggregator sliceBoardListing sweepGrace=336h0m0s"
	}
	registry := All(nil)
	for name, s := range registry {
		if s.Provider() != name {
			t.Errorf("%s is registered under %q", s.Provider(), name)
		}
		got := markersOf(s)
		if markers, ok := want[name]; !ok {
			t.Errorf("providerMarkers lacks a line for this adapter: %s %s", name, got)
		} else if got != markers {
			t.Errorf("%s declares %q, its line in providerMarkers says %q", name, got, markers)
		}
	}
	for name := range want {
		if _, ok := registry[name]; !ok {
			t.Errorf("%s has a line in providerMarkers and no adapter in All", name)
		}
	}
}

// markersOf spells out every capability s declares, in one fixed order.
func markersOf(s Source) string {
	var out []string
	for _, m := range []struct {
		name string
		has  bool
	}{
		{"boardless", declares[boardless](s)},
		{"boardValidator", declares[boardValidator](s)},
		{"aggregator", declares[aggregator](s)},
		{"social", declares[social](s)},
		{"unknownOrigin", declares[unknownOrigin](s)},
		{"selfClosing", declares[selfClosing](s)},
		{"probeClosing", declares[probeClosing](s)},
		{"fullCatalog", declares[fullCatalog](s)},
		{"sliceBoardListing", declares[sliceBoardListing](s)},
		{"livenessProbed", declares[livenessProbed](s)},
		{"fullBoardListing", declares[fullBoardListing](s)},
		{"emptyBoardListing", declares[emptyBoardListing](s)},
		{"hydrating", declares[HydratingSource](s)},
		{"streaming", declares[StreamingSource](s)},
		{"coverageGated", declares[CoverageGated](s)},
		{"companyDescriber", declares[CompanyDescriber](s)},
		{"regionScopedBoards", declares[RegionScopedBoards](s)},
	} {
		if m.has {
			out = append(out, m.name)
		}
	}
	if g, ok := s.(sweepGrace); ok {
		out = append(out, "sweepGrace="+g.SweepGrace().String())
	}
	if g, ok := s.(maxUnseen); ok {
		out = append(out, "maxUnseen="+g.MaxUnseen().String())
	}
	return strings.Join(out, " ")
}

func declares[T any](s Source) bool {
	_, ok := s.(T)
	return ok
}

// providerMarkers has one line per provider key: the key, then what markersOf reads off its adapter.
// The reason for a marker is on the adapter's own method. eightfold and reed must stay hydrating and
// never streaming: the pipeline tries FetchStream first, and that re-reads every stored posting. The
// WhatJobs markets share one set, which the test adds.
const providerMarkers = `
10ml boardless
2gis boardless
4dayweek boardless aggregator
aarivi boardless aggregator hydrating sweepGrace=336h0m0s
academictransfer boardless aggregator hydrating
adp
adpmyjobs hydrating
adzuna aggregator probeClosing livenessProbed
aijobs boardless aggregator hydrating
airswift boardless
alfabank boardless
alibaba boardless fullBoardListing
alignerr boardless
amazon boardless
apple boardless
applicantpro
applicantstack fullBoardListing hydrating
applitrack hydrating
appone hydrating
arbeitnow boardless aggregator
arbeitsagentur fullBoardListing hydrating
arc boardless aggregator fullCatalog hydrating coverageGated
ashby fullBoardListing emptyBoardListing
ashbygraphql
asus boardless fullBoardListing hydrating
authenticjobs boardless aggregator hydrating
avature hydrating
aviasales boardless
avito boardless
awwwards boardless aggregator hydrating
bairesdev boardless hydrating
bamboohr fullBoardListing emptyBoardListing
bayt aggregator fullBoardListing hydrating
beehire fullBoardListing emptyBoardListing
beesite fullBoardListing hydrating
berlinstartupjobs boardless aggregator hydrating
betterteam
bizneo hydrating
braintrust boardless aggregator fullCatalog hydrating
brassring fullBoardListing hydrating
breezy fullBoardListing emptyBoardListing
briefhq
builtin boardless aggregator sliceBoardListing hydrating coverageGated sweepGrace=720h0m0s
bullhorn
bumeran boardless aggregator hydrating coverageGated
cadremploi boardless aggregator hydrating
cake boardless aggregator hydrating
careerjet aggregator sweepGrace=336h0m0s
careerplug fullBoardListing hydrating
careersgov boardless aggregator
careerspage
catchtalents boardValidator fullBoardListing hydrating
catho boardless aggregator hydrating
catsone
cbop boardless aggregator fullCatalog
cerulean aggregator probeClosing livenessProbed
charityjob boardless aggregator hydrating
civilservicejobs boardless aggregator fullCatalog hydrating
clearancejobs boardless aggregator hydrating
clearedjobs boardless aggregator hydrating sweepGrace=336h0m0s
cleverstaff
clinch hydrating
comeet
compleo
computrabajo aggregator hydrating coverageGated
concludis fullBoardListing hydrating
cornerstone
coveto fullBoardListing hydrating
crelate aggregator
crossover boardless aggregator
cryptocurrencyjobs boardless aggregator
cryptojobslist boardless aggregator hydrating
curately fullBoardListing emptyBoardListing hydrating
cutshort boardless aggregator fullBoardListing
cvbankas boardless aggregator hydrating
cvonline boardValidator aggregator hydrating sweepGrace=48h0m0s
cvwarehouse fullBoardListing
darwinbox fullBoardListing
dassault boardless fullBoardListing
dataart boardless
dayforce
deel
devglobaljobs boardless aggregator sliceBoardListing hydrating coverageGated sweepGrace=720h0m0s
devitjobscom boardless aggregator hydrating coverageGated
devitjobsnl boardless aggregator hydrating coverageGated
devitjobsuk boardless aggregator hydrating coverageGated
dice boardless aggregator hydrating coverageGated sweepGrace=744h0m0s
digitalrecruiters fullBoardListing hydrating
djinni boardless aggregator livenessProbed
dodo boardless
domclick boardless
dou boardless aggregator hydrating sweepGrace=720h0m0s
dover hydrating
dribbble boardless aggregator hydrating
dsml boardless aggregator hydrating
dualoo boardless aggregator hydrating
dvinci fullBoardListing
dynamitejobs boardless aggregator sliceBoardListing hydrating sweepGrace=720h0m0s
earcu hydrating
easycruit fullBoardListing hydrating
echojobs boardless aggregator livenessProbed hydrating sweepGrace=336h0m0s
edjoin aggregator fullBoardListing hydrating
efinancialcareers boardless aggregator fullCatalog streaming
eightfold fullBoardListing hydrating
eightythousandhours boardless aggregator fullCatalog
emagine boardless hydrating
employercareers boardValidator
employmenthero boardValidator fullBoardListing
emply fullBoardListing
empregos boardless aggregator livenessProbed hydrating
energyjobline boardless aggregator hydrating
engage aggregator
englishjobsgermany boardless aggregator hydrating
enlizt
epam
eploy fullBoardListing hydrating
epreselec fullBoardListing hydrating
erecruiter hydrating
ess boardless aggregator fullCatalog hydrating coverageGated
eures aggregator fullBoardListing hydrating
factorial
feinaactiva boardless aggregator streaming
feishujobs fullBoardListing
firefish fullBoardListing hydrating
flatchr fullBoardListing
flexprofessionals boardless
foundit boardless aggregator hydrating sweepGrace=168h0m0s
founditgulf boardless aggregator hydrating sweepGrace=168h0m0s
foxconn boardless hydrating
francetravail aggregator
freelancermap boardless aggregator fullCatalog hydrating
freework boardless aggregator hydrating coverageGated
freshteam hydrating
friendwork fullBoardListing
functionalworks boardless aggregator
garena boardless fullBoardListing
geekhunter fullBoardListing
geekjob boardless aggregator fullCatalog
gem sweepGrace=24h0m0s
gemeentebanen boardless aggregator hydrating
germantechjobs boardless aggregator hydrating coverageGated
gethired
getinit boardless aggregator hydrating
getmanfred boardless aggregator
getmatch boardless aggregator
getonbrd boardless aggregator
getro aggregator hydrating
glints boardless aggregator fullCatalog hydrating
gohire hydrating
golangjobs boardless aggregator fullCatalog
google boardless
gr8people
gradcracker boardless aggregator fullCatalog hydrating coverageGated
greenhouse fullBoardListing emptyBoardListing companyDescriber
greythr fullBoardListing
gulftalent boardless aggregator fullCatalog hydrating
gupy fullBoardListing hydrating
gusto fullBoardListing hydrating
habr_career boardless aggregator fullCatalog
hackernews boardless aggregator social fullCatalog
halyk boardless fullBoardListing
harri fullBoardListing hydrating
hcshiring fullBoardListing hydrating
helixjobs fullBoardListing hydrating
hellowork boardless aggregator hydrating sweepGrace=720h0m0s
herkey boardless aggregator fullCatalog hydrating coverageGated
herp fullBoardListing
hh aggregator livenessProbed hydrating
hibob
higherme fullBoardListing
himalayas boardless aggregator livenessProbed
hirebridge hydrating
hireclick fullBoardListing hydrating
hirehive fullBoardListing
hireology
hiringroom fullBoardListing hydrating
hiringthing fullBoardListing emptyBoardListing hydrating
hirist aggregator hydrating coverageGated
homerun fullBoardListing hydrating
hrmanager fullBoardListing
hrmdirect fullBoardListing
hrmos fullBoardListing
hroffice fullBoardListing hydrating
hrsmart fullBoardListing hydrating
hubstafftalent boardless aggregator hydrating
humanbit fullBoardListing
huntflow
hurma
hzz boardless aggregator fullCatalog hydrating coverageGated
ibm boardless fullBoardListing
icims fullBoardListing
ictjobs boardless aggregator hydrating
idealtraits fullBoardListing emptyBoardListing hydrating
iimjobs aggregator hydrating coverageGated
indeed aggregator hydrating sweepGrace=720h0m0s
infoempleo boardless aggregator hydrating coverageGated
infojobs boardless aggregator fullCatalog hydrating
infojobsbr aggregator hydrating coverageGated
infostud boardless aggregator fullCatalog hydrating coverageGated
inhire
inploi fullBoardListing hydrating
instaffo boardless aggregator
instahyre aggregator hydrating coverageGated
intervieweb hydrating
ismartrecruit
isolvedhire
itechart
itjobs boardless aggregator hydrating coverageGated
itviec boardless aggregator hydrating
japandev boardless aggregator hydrating
jazzhr fullBoardListing
jettycloud boardless
jibe
job104 aggregator
jobappnetwork
jobbankca boardless aggregator hydrating sweepGrace=840h0m0s
jobbankdk boardless aggregator hydrating coverageGated
jobboardly aggregator fullBoardListing
jobdanmark boardless aggregator fullCatalog
jobgether boardless aggregator fullCatalog hydrating
jobicy boardless aggregator livenessProbed
jobindex boardless aggregator
jobkorea boardless aggregator sliceBoardListing hydrating sweepGrace=72h0m0s
jobleads aggregator hydrating sweepGrace=336h0m0s
jobmesh boardless aggregator hydrating sweepGrace=336h0m0s
jobnet boardless aggregator fullCatalog
jobroom boardless aggregator fullCatalog
jobsacuk boardless aggregator hydrating
jobsch boardless aggregator hydrating coverageGated
jobscore
jobscz boardless aggregator fullCatalog hydrating
jobsge boardless aggregator fullCatalog hydrating
jobspage fullBoardListing
jobspresso boardless aggregator
jobstash boardless aggregator fullCatalog
jobteaser aggregator hydrating coverageGated
jobtech boardless aggregator selfClosing streaming
jobvite fullBoardListing
jobylon boardless aggregator fullCatalog hydrating
join fullBoardListing
jooble aggregator sweepGrace=336h0m0s
joppy boardless aggregator
joveo boardValidator aggregator fullCatalog
jumpit boardless aggregator fullCatalog hydrating
justjoin boardless aggregator fullCatalog hydrating
justremote boardless aggregator hydrating coverageGated
kalibrr aggregator fullBoardListing
kariyernet boardless aggregator hydrating
karriereat boardless aggregator fullCatalog hydrating
kaspersky boardless hydrating
kaspi boardless
keka fullBoardListing
kenjo fullBoardListing hydrating
kontur boardless hydrating
kuper boardless
lamoda boardless
landingjobs boardless aggregator
lesta boardless hydrating
lever fullBoardListing emptyBoardListing
levtech boardless aggregator hydrating
likeit
linkedin aggregator probeClosing livenessProbed hydrating
livehire hydrating
loxo
lumenalta boardless
luxoft
magnit boardless hydrating
manatal
mediatek boardless fullBoardListing hydrating
megafon boardless hydrating
meincheckin hydrating
meituan boardless fullBoardListing
meta boardless
micro1 boardless
mindsight
mojedelo boardless aggregator fullCatalog hydrating coverageGated
mojposao aggregator fullBoardListing hydrating coverageGated
mokahr fullBoardListing hydrating
mts boardless
mtslink boardless
mycareersfuture boardless aggregator fullCatalog streaming
mynavi aggregator hydrating coverageGated
naukri aggregator sliceBoardListing hydrating coverageGated sweepGrace=336h0m0s
naukrigulf boardless aggregator fullCatalog hydrating sweepGrace=72h0m0s
neogov fullBoardListing
netempregos boardless aggregator hydrating coverageGated sweepGrace=720h0m0s
njoyn boardValidator fullBoardListing hydrating
nodesk boardless aggregator
nofluffjobs boardless aggregator hydrating
northstone
nsz boardless aggregator hydrating coverageGated
occ aggregator hydrating
odoo
onapply boardless aggregator
onlyfy fullBoardListing hydrating
onstrider boardless
oorwin fullBoardListing hydrating
opencats
optius boardless aggregator fullCatalog hydrating coverageGated
oracle hydrating
orion boardless
ozon boardless
pageup fullBoardListing
pandape fullBoardListing emptyBoardListing hydrating
pandapelatam fullBoardListing emptyBoardListing hydrating
paradox fullBoardListing hydrating
paycom fullBoardListing
paycor
paylocity fullBoardListing hydrating
peopleforce fullBoardListing
peoplesoft fullBoardListing hydrating
personio fullBoardListing emptyBoardListing
phenom hydrating
pinpoint
polymer fullBoardListing
posaohr boardless aggregator hydrating coverageGated
potok fullBoardListing hydrating
powertofly boardless aggregator fullCatalog
pracuj boardless aggregator hydrating coverageGated
profession aggregator fullBoardListing hydrating
prospective fullBoardListing hydrating
ptsecurity boardless
pyjamahr fullBoardListing
pythonorg boardless aggregator hydrating
quanta boardless
quickin
radancy
rapyd
realtek boardless hydrating
recruitee fullBoardListing emptyBoardListing
recruiter_co_kr
recruiterflow fullBoardListing
recruitify fullBoardListing hydrating
recruitingsolutions
recrutei fullBoardListing
reed boardless aggregator hydrating
refline boardless aggregator hydrating
remjobs boardless aggregator sweepGrace=336h0m0s
remote100k boardless aggregator fullCatalog hydrating
remotedotcom boardless aggregator hydrating coverageGated
remotejobsfinder boardless aggregator hydrating
remoteok boardless aggregator livenessProbed hydrating
remotive boardless aggregator
remotli boardless aggregator
rexx hydrating
rippling
rocketjobs boardless aggregator fullCatalog hydrating
rostelecom boardless
rwb boardless
sapoemprego boardless aggregator hydrating
saramin boardless aggregator hydrating sweepGrace=72h0m0s
sber boardless
scalis fullBoardListing
schoolspring aggregator hydrating
seamlesshiring fullBoardListing emptyBoardListing
secrettelaviv boardless aggregator hydrating sweepGrace=720h0m0s
selectel boardless hydrating
selfrecruit fullBoardListing
senior
servicepublic boardless aggregator hydrating coverageGated sweepGrace=120h0m0s
shine boardless aggregator hydrating coverageGated
sitemapldjson unknownOrigin fullBoardListing hydrating
skipthedrive boardless aggregator hydrating
smartrecruiters fullBoardListing hydrating
softgarden
solides
solidjobs aggregator
sourceflow boardValidator fullBoardListing emptyBoardListing
spainjobs boardless aggregator hydrating coverageGated
spark
speedrun
staffam boardValidator aggregator
staffy boardless fullBoardListing
startupandvc boardless aggregator
startupjobs boardless aggregator fullCatalog hydrating coverageGated
startupmap boardless aggregator fullCatalog hydrating
successfactors fullBoardListing hydrating
swissdevjobs boardless aggregator hydrating coverageGated
taleez boardless aggregator hydrating
talentadore
talentbrew hydrating
talentclue fullBoardListing hydrating
talentglade boardValidator fullBoardListing hydrating
talenthr
talentlyft
talentsoft hydrating
talentstorm fullBoardListing
taleo fullBoardListing streaming
taleobe fullBoardListing
tbank boardless
teamex boardless aggregator
teamlyzer boardless aggregator fullCatalog hydrating
teamtailor fullBoardListing hydrating
techinasia boardless aggregator fullCatalog
techreferrals boardless aggregator social hydrating
techtree boardless aggregator
tecla boardless aggregator
telegramcareers boardless
tencent boardless fullBoardListing hydrating
tenstreet hydrating
thehub boardless aggregator
themuse boardless aggregator fullCatalog hydrating
tochka boardless
topco boardless aggregator
torre boardless aggregator hydrating
traffit
trakstar
trinethire hydrating
trudvsem fullBoardListing
turijobs boardless aggregator hydrating coverageGated
tyomarkkinatori boardless aggregator fullCatalog hydrating
uber boardless
ukg fullBoardListing hydrating
ukgready hydrating
umantis hydrating
undutchables boardless fullCatalog hydrating
unstop boardless aggregator fullCatalog
usajobs boardless aggregator
uzum boardless
vagas boardless aggregator hydrating coverageGated
velorahr fullBoardListing
vention
vietnamworks boardless aggregator hydrating
viterbit hydrating
vk boardless
vouch
wantapply boardless aggregator fullCatalog sweepGrace=10m0s maxUnseen=30m0s
wellfound aggregator
werecruit
werkenvoornederland boardless aggregator hydrating
weworkremotely boardless aggregator
work180 aggregator hydrating coverageGated
workable fullBoardListing emptyBoardListing companyDescriber
workablemarketplace
workatastartup boardless aggregator
workday boardValidator fullBoardListing emptyBoardListing hydrating
workforceaustralia boardless aggregator fullCatalog
workingnomads boardless aggregator
workllama boardValidator fullBoardListing
worknew boardless aggregator fullCatalog hydrating
workstream fullBoardListing hydrating
workwise boardless aggregator hydrating
wpyoast
wttj aggregator fullBoardListing hydrating coverageGated
wuzzuf aggregator fullBoardListing
x5 boardless hydrating
xing boardless aggregator hydrating
yandex boardless
yandexcrowd boardless
zohorecruit
`
