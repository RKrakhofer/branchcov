# Existing Software – Recherche Branch-Coverage für Go

Recherchedatum: **2026-12-25** (SearXNG auf `ai`, GitHub-API, pkg.go.dev, Codeberg-API,
SourceForge, awesome-go; `websearch` bewusst nicht genutzt – deterministischer HTTP 402).
2. Pass (gleicher Tag, breitere Queries + Fork-Scan + gomcdc/pkg.go.dev-Deep-Dive) bestätigt
das Bild und ergänzt **gomcdc** sowie den aktiven gobco-Fork **oliveagle/gobco**.

Frage: Gibt es bereits Tools, die aus einem `go test -coverprofile` **Branch-Coverage (C1)**
ableiten – also Post-Processing ohne Instrumentierung? Und wie verhält sich branchcov
dazu?

## Direkte Vergleichkandidaten (C1/Decision-Coverage für Go)

| Projekt | URL | Lizenz | Aktivität | Ansatz | Overlap | Entscheidung |
|---|---|---|---|---|---|---|
| gobce | github.com/keyskey/gobce | **keine** (GitHub: `license: null`) | erstellt 2026-04, letzter Push 2026-05, 1★ | coverprofile + „lightweight AST/CFG analysis" → **estimated C1** (README: bewusst „estimated", nicht exakt) | ~85 % (gleicher Ansatz; branchcov hat pro-Outcome-`Unknown`-Semantik, select-Support, Edge-Case-Handling, JSON/Text-Report, CI-Gates) | **nein** – keine Lizenz ⇒ Fork/Übernahme rechtlich verbaut; reifer als branchcov nicht |
| gomcdc | github.com/shrydev2020/gomcdc | MIT | erstellt 2026-07, letzter Push 2026-10, 1★, Go 1.26+ (Linux/macOS) | **AST-Instrumentierung/Source-Rewrite** (kein coverprofile-Post-Processing); führt Tests selbst aus (`record/merge/analyze/report`); misst Statement/Function/Decision/Condition/Switch- & Type-Switch-Clause-Body+Selection/Select-Clause-Body/Unique-Cause+Masking MC/DC; HTML/JSON/CI-Gates (`require`) | ~55 % (Decision/Branch-Outcomes überlappen, aber ganz anderer Scope: MC/DC/Safety-Tool, deutlich schwerer, braucht eigenes Testlauf-Setup statt bestehendes Profil) | **nein** – nicht ersetzend (anderes Problem/Schnittstelle); interessant als Referenz für Umfang/MC/DC |
| cover | github.com/jba/cover | **keine** | erstellt/letzter Push 2026-11, 0★ | Build-Overlay-Instrumentierung + atomare Counter; führt Tests selbst aus; meldet unbedeckte Statements + Branch-Outcomes (`skipped`/`uncovered`) | ~60 % (gleiches Problem, anderer Mechanismus; kein Prozent-Report/JSON) | **nein** – keine Lizenz |
| bcov | github.com/fupacat/bcov | **PolyForm Strict 1.0.0** (non-commercial, kein Modifizieren/Weitergeben) | 2026-10, 0★ | Overlay-Instrumentierung, zählt jeden Decision-Outcome; synthetisches default für switch ohne default; **select abgelehnt**, TestMain nicht unterstützt | ~70 % konzeptionell | **nein** – Lizenz verbietet kommerzielle Nutzung und Modification |
| diverse „branch-coverage"-Cmds | z. B. github.com/jodoherty/websocket-go/cmd/branchcov (Unlicense, „agentically generated"), github.com/Xquik-dev/*/cmd/branch-coverage (Apache-2.0-Boilerplate) | teils Unlicense/Apache | 2026-10→12, 0★ | KI-generierte Nebengeschenke in unrelated Repos, kein substanzielles Projekt | < 30 % | **nein** – kein ernster Kandidat |

## Etabliertes Tool (anderer Ansatz – Instrumentierung statt Post-Processing)

| Projekt | URL | Lizenz | Aktivität | Ansatz | Overlap | Entscheidung |
|---|---|---|---|---|---|---|
| gobco | github.com/rillig/gobco | BSD-2-Clause | erstellt 2018, **letzter Push 2026-05** (TestMain-Support), 90★, 19 Forks, 15 Forks gescannt (keiner mit C1-Weiterentwicklung) | Source-zu-Source-Instrumentierung boolescher Ausdrücke + Counter; `go test`-Durchlauf; meldet „condition X war N-mal true aber nie false"; Custom-Conditions via `_ = x > 50`; **kein select**; findet keine komplett ungenutzten Funktionen | ~50 % (Ziel gleich: fehlende Branch-Outcomes; Mechanismus anders: muss Code instrumentieren + Tests neu ausführen, liefert Condition-Coverage statt C1-% aus bestehendem Profil) | **nutzen als Referenz** – komplementär, nicht ersetzend |

Sonderfall Fork: **oliveagle/gobco** (pushed 2026-11, +31 Commits ahead) – kein C1-Ableger,
sondern ergänzt gobco im selben Repo um `gomut` (Mutation-Testing-Tool); README/Instrumenter
zu Coverage unverändert.

## Angrenzende Tools (kein C1 aus coverprofile)

- **goccy/tobari** (82★, Lizenz NOASSERTION, 2025-11→2026-10) – scoped coverage outside unit tests.
- **Chapati-Systems/covpeek** (AGPL-3.0) – Multi-Language-Report-*Parser* (Go nativ, LCOV, Cobertura); leitet nichts ab.
- **vladopajic/go-test-coverage**, **coverlint**, **qiniu/goc**, **go-carpet**, **prettycov**, **goveralls** – Schwellenwerte/Reports/Visualisierung (Statements).
- **Azure/gocover** – „branch" = Git-Branch-Diff-Coverage (andere Bedeutung).
- **scov** (stone.code) – gcov/llvm-cov-Verarbeitung (nicht Go).
- **boumenot/gocover-cobertura** (159★, MIT, Push 2026-12) / **AlekSi/gocov-xml** (146★, MIT) – coverprofile → Cobertura-XML (nur Statements).
- **awesome-go** (Stand 2026-12): Coverage-Sektion enthält keines der o.g. Branch-Ableitungs-Tools.

## Verschwunden / nicht mehr verfügbar (nur pkg.go.dev-Index)

- **srvgit/gocove** (MIT, „branch coverage with TestMain integration", 2026-04) – Repo inzwischen 404.
- **alx99/go-bcov** (BSD-3, v1.0.4, 2024-09) – Repo 404.
- **junhwi/gobco** (2020, keine Lizenz) – alter gobco-Fork.
- **codeberg.org/canoozie/coverage-now** (MIT) – Codeberg-API 404.
- SourceForge-Directory: keine Treffer für Go-Branch-Coverage.

## Nativer Go-Kontext

`go test -cover` zählt weiterhin nur Statements (Go 1.26). Die Lücke besteht seit
mindestens 2016 (SO-Frage 37363691 „Getting branch coverage for golang tests");
auch in Go 1.27 (Lieferung August 2026) ist kein natives C1/Branch-Coverage-Feature
auszumachen – genau davon zehrt branchcov. GitHub-Issue-Suche `branch coverage` in
`golang/go` liefert 276 Treffer, aber keinen konsolidierten Proposal/Plan für C1.

## Kreuzcheck über GitHub-Suche (2. Pass)

Direkte GitHub-Repo-Suchen (sort=updated): `golang branch coverage` → **3 Treffer**
(`keyskey/gobce`, `rillig/gobco`, `junhwi/gobco`); `go branch coverage coverprofile ast` →
**1 Treffer** (`gobce`); `go c1 coverage`, `golang coverage branch outcome`, `gobco fork` →
**0 Treffer**. `gomcdc` taucht nur über die breitere Web-/Topic-Suche auf, nicht über die
Coverprofile-Query – ein weiterer Beleg dafür, dass der exakte branchcov-Ansatz (C1 aus
bestehendem `coverprofile`) praktisch unbesetzt ist.

## Fazit

- **Direkte Konkurrenten mit gleichem Ansatz existieren** (gobce, jba/cover, fupacat/bcov),
  sind aber alle 2026 entstanden, unbeachtet (0–1★) und **lizenziert entweder gar nicht
  oder restriktiv** – Fork/Übernahme scheitert. Kein Kandidat, branchcov abzulösen.
- **Breitester Neuling im Feld: `shrydev2020/gomcdc`** (MIT, 1★) deckt mit 11 Metriken
  bis MC/DC deutlich mehr ab, arbeitet aber per AST-Instrumentierung + eigenem Testlauf und
  setzt Go 1.26 voraus; ersetzt branchcovs „Profil rein → C1 raus"-Workflow nicht.
- **Das etablierte Tool der Nische ist rillig/gobco** (BSD-2, aktiv seit 2018) – misst
  aber Condition-Coverage via Instrumentierung und muss die Tests neu ausführen.
  branchcovs Vorteil: Post-Processing eines **bereits vorhandenen** Profils (z. B. CI-Artefakt),
  ohne Re-Instrumentierung; dafür ohne gobcos Custom-Condition-Syntax.
- **Entscheidung: branchcov bleibt eigenständige Neuimplementierung** (war sie bereits).
  Optional: Ideen aus gobco übernehmen (z. B. `_ = cond`-Syntax für erzwungene Conditions)
  oder branchcov im README als verwandt zu gobco einordnen.