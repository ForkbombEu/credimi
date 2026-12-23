// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package reportpdf

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/go-pdf/fpdf"
	"github.com/stretchr/testify/require"
)

func TestParseSourceMarkdown(t *testing.T) {
	source := ParseSourceMarkdown(`# Test

## Objective
Prove wallet behavior.

## References
[OID4VP]

## Profile applicability
EUDI_generic

## EUDI-wallet relevancy
EUDI_required

## Preconditions
Wallet contains PID.

## Test Scenario
1. Open request.
2. Share PID.

## Expected results
1. Presentation succeeds.
`)

	require.Equal(t, "Test", source.Title)
	require.Equal(t, "Prove wallet behavior.", source.Objective)
	require.Equal(t, "EUDI_generic", source.Applicability)
	require.Equal(t, "Wallet contains PID.", source.Preconditions)
	require.Contains(t, source.Scenario, "2. Share PID.")
	require.Equal(t, "1. Presentation succeeds.", source.ExpectedResults)
}

func TestLoadMaterialsFindsCatalogAndSource(t *testing.T) {
	tests := []struct {
		suite  string
		testID string
	}{
		{suite: "", testID: "WS_RP_IA_MainInteraction__003"},
		{suite: "wallet_solution/attestation_provider", testID: "WS_AP_IA_Supportive_010a"},
	}
	for _, tt := range tests {
		t.Run(tt.testID, func(t *testing.T) {
			definitions, sources, warnings := LoadMaterials(
				tt.suite,
				engine.SourceRevision,
				[]string{tt.testID},
			)
			require.Empty(t, warnings)
			require.Equal(t, tt.testID, definitions[tt.testID].ID)
			require.NotEmpty(t, sources[tt.testID].Objective)
			require.NotEmpty(t, sources[tt.testID].Scenario)
			require.NotEmpty(t, sources[tt.testID].ExpectedResults)
		})
	}
}

func TestLoadMaterialsPreservesRequirementsAcrossRefresh(t *testing.T) {
	const (
		renamed = "WS_RP_SM_RpIntegrity__013b_UF"
		retired = "WS_RP_SM_RpIntegrity__028"
		changed = "WS_AP_IA_MainInteraction_030b"
	)
	for _, revision := range []string{"", engine.SourceRevision} {
		_, rp, warnings := LoadMaterials("", revision, []string{renamed, retired})
		require.Empty(t, warnings)
		_, ap, warnings := LoadMaterials(
			"wallet_solution/attestation_provider",
			revision,
			[]string{changed},
		)
		require.Empty(t, warnings)
		require.Contains(t, rp[retired].URL, "/"+previousRevision+"/")
		require.Contains(t, rp[retired].Objective, "unsigned")
		if revision == "" {
			require.NotContains(t, rp[renamed].ExpectedResults, "also no error response")
			require.Contains(t, rp[renamed].URL, "/RpIntegrity/"+renamed+".md")
			require.NotContains(t, ap[changed].Preconditions, "credential_request_encryption")
		} else {
			require.Contains(t, rp[renamed].ExpectedResults, "also no error response")
			require.Contains(t, rp[renamed].URL, "#ws_rp_sm_rpintegrity_013b_uf")
			require.Contains(t, ap[changed].Preconditions, "credential_request_encryption")
		}
	}
}

func TestLoadMaterialsKeepsReclassifiedAndWithdrawnReports(t *testing.T) {
	const (
		oldID = "WS_RP_SM_SessionEncryption__013"
		newID = "WS_RP_SM_IssuerIntegrity_002"
		jarID = "WS_AP_MS_ProtocolMessages_034b"
	)
	defs, sources, warnings := LoadMaterials("", engine.SourceRevision, []string{oldID, newID})
	require.Empty(t, warnings)
	require.Equal(t, "security_mechanisms.session_encryption", defs[oldID].Suite.Section)
	require.Equal(t, "security_mechanisms.issuer_integrity", defs[newID].Suite.Section)
	require.Contains(t, sources[oldID].URL, "/SessionEncryption/"+oldID+".md")
	require.Contains(t, sources[newID].URL, "#ws_rp_sm_issuerintegrity_002")

	for _, revision := range []string{"", engine.SourceRevision} {
		_, ap, warnings := LoadMaterials(
			"wallet_solution/attestation_provider",
			revision,
			[]string{jarID},
		)
		require.Empty(t, warnings)
		require.Contains(t, ap[jarID].URL, "/"+previousRevision+"/")
		require.Contains(t, ap[jarID].URL, jarID+".md")
	}
}

func TestLoadMaterialsDoesNotSubstituteCurrentSourcesForUnknownRevisions(t *testing.T) {
	const id = "WS_RP_SM_RpIntegrity__013b_UF"
	definitions, sources, warnings := LoadMaterials("", "unknown", []string{id})
	require.Contains(t, definitions, id)
	require.Empty(t, sources)
	require.Contains(t, warnings, "unknown FCAF source revision: unknown")
}

func TestLoadMaterialsRejectsSuitePaths(t *testing.T) {
	definitions, sources, warnings := LoadMaterials("../relying_party", "", []string{"x"})
	require.Empty(t, definitions)
	require.Empty(t, sources)
	require.Equal(
		t,
		[]string{`FCAF report suite "../relying_party" is not a <sut>/<role> suite`},
		warnings,
	)
}

func TestFCAFSourceURLAnchorsOnSourceHeading(t *testing.T) {
	// Anchors observed on the FCAF test-cases page; each heading differs from
	// the source file name the Credimi test ID comes from, or keeps a hyphen.
	tests := []struct {
		heading string
		anchor  string
	}{
		{
			heading: "WS_RP_DM_CredentialMetadata_CredentialStructure007",
			anchor:  "ws_rp_dm_credentialmetadata_credentialstructure007",
		},
		{heading: "WS_RP_IA_Engagement_001", anchor: "ws_rp_ia_engagement_001"},
		{
			heading: "WS_RP_DM_AddressData_Emailaddress_PID_IETF-sd-jwt-vc_001",
			anchor:  "ws_rp_dm_addressdata_emailaddress_pid_ietf-sd-jwt-vc_001",
		},
		{heading: "  Résumé -- (draft)  ", anchor: "resume-draft"},
	}
	for _, tt := range tests {
		t.Run(tt.heading, func(t *testing.T) {
			require.Equal(
				t,
				"https://conformance.eudi.dev/latest-draft/fcaf/suts/wallet_solution/relying_party/test-cases/#"+tt.anchor,
				SourceURL("", tt.heading),
			)
		})
	}

	require.Equal(
		t,
		"https://conformance.eudi.dev/latest-draft/fcaf/suts/wallet_solution/attestation_provider/test-cases/#ws_ap_ia_supportive_010a",
		SourceURL("wallet_solution/attestation_provider", "WS_AP_IA_Supportive_010a"),
	)
	require.Empty(t, SourceURL("", ""))
	require.Empty(t, SourceURL("wallet_solution/../x", "WS_AP_IA_Supportive_010a"))
}

func TestBuildDocumentShowsOnlyCitedScreenshots(t *testing.T) {
	report := engine.Report{
		ExecutedTests: []engine.ExecutedTest{
			{
				TestID: "WS_RP_TEST__001",
				Status: "passed",
				Assertions: []engine.ExecutedCheck{
					{ID: "visual", Status: "passed", EvidenceKeys: []string{"visual_evidence"}},
				},
				Evidence: []engine.ExecutedEvidence{{
					Name:   "visual_evidence",
					Key:    "pipeline.a.outputs.visual_evidence",
					Visual: []string{"https://app.test/a.png", "https://app.test/b.png"},
				}},
			},
			{
				TestID: "WS_RP_TEST__002",
				Status: "failed",
				Assertions: []engine.ExecutedCheck{
					{ID: "protocol", Status: "failed", EvidenceKeys: []string{"protocol_evidence"}},
				},
				Evidence: []engine.ExecutedEvidence{{
					Name: "protocol_evidence",
					Key:  "pipeline.b.outputs.protocol_evidence",
				}},
			},
		},
		Evidence: engine.EvidenceMap{
			"pipeline.a.outputs.visual_evidence": {
				Value: []any{"https://app.test/a.png", "https://app.test/b.png"},
			},
		},
	}

	document := BuildDocument(Input{
		Report:  report,
		RawJSON: []byte(`{"status":"failed"}`),
		Images: []ImageAsset{
			{Filename: "a.png", Data: []byte("a")},
			{Filename: "b.png", Data: []byte("b")},
			{Filename: "uncited.png", Data: []byte("u")},
		},
		Cited: map[string][]string{
			"WS_RP_TEST__001": {"b.png", "missing.png", "a.png"},
		},
	})

	tests := document.Categories[0].Groups[0].Tests
	require.Equal(
		t,
		[]ImageAsset{
			{Filename: "b.png", Data: []byte("b")},
			{Filename: "a.png", Data: []byte("a")},
		},
		tests[0].Images,
	)
	require.Empty(t, tests[1].Images)
	require.Equal(
		t,
		[]string{
			"test WS_RP_TEST__002 references missing evidence key pipeline.b.outputs.protocol_evidence",
		},
		document.Warnings,
	)
	require.NotEmpty(t, document.JSONSHA256)
}

func TestReferenceFilenameAndPreparation(t *testing.T) {
	require.Equal(
		t,
		"step.png",
		ReferenceFilename("https://app.test/api/files/pipeline_results/record/step.png?token=x"),
	)
	require.Equal(t, "", ReferenceFilename("https://app.test/"))

	prepared, err := PrepareImage(testPNG(t))
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(prepared, []byte{0xFF, 0xD8}))

	_, err = PrepareImage([]byte("not an image"))
	require.Error(t, err)
}

func TestRenderEmbedsVisualEvidenceImage(t *testing.T) {
	report := engine.Report{
		Suite:  "wallet_solution/relying_party",
		Status: "passed",
		Summary: engine.Summary{
			Pass: 1,
		},
		ExecutedTests: []engine.ExecutedTest{
			{
				TestID: "WS_RP_DM_AddressData_Emailaddress_PID_IETF-sd-jwt-vc_001",
				Status: "passed",
				Assertions: []engine.ExecutedCheck{
					{
						ID:           "email_present",
						Status:       "passed",
						EvidenceKeys: []string{"visual_evidence"},
					},
				},
			},
		},
		Evidence: engine.EvidenceMap{
			"visual_evidence": {Type: "json.array", Value: []any{"https://app.test/visual.png"}},
		},
	}
	imageData, err := PrepareImage(testPNG(t))
	require.NoError(t, err)
	document := BuildDocument(Input{
		Report:  report,
		RawJSON: []byte(`{"status":"passed"}`),
		Images: []ImageAsset{
			{Filename: "visual.png", Data: imageData},
		},
		Cited: map[string][]string{
			"WS_RP_DM_AddressData_Emailaddress_PID_IETF-sd-jwt-vc_001": {"visual.png"},
		},
		Metadata: Metadata{
			PipelineName: "FCAF complete validation",
			WorkflowID:   "workflow-1",
			RunID:        "run-1",
			GeneratedAt:  time.Date(2026, time.August, 28, 0, 0, 0, 0, time.UTC),
			JSONFilename: "fcaf-assessment.json",
		},
	})

	data, err := Render(context.Background(), document)
	require.NoError(t, err)
	require.True(t, bytes.Contains(data, []byte("/Subtype /Image")))
}

func TestRenderProducesMultipagePDF(t *testing.T) {
	tests := make([]engine.ExecutedTest, 0, 18)
	for index := range 18 {
		tests = append(tests, engine.ExecutedTest{
			TestID: "WS_RP_LONG__" + string(rune('A'+index)),
			Title:  "Long FCAF test explanation",
			Status: "passed",
			Assertions: []engine.ExecutedCheck{
				{ID: "assertion", Status: "passed", Message: "Evidence satisfies expected result."},
			},
		})
	}
	report := engine.Report{
		Suite:         "wallet_solution/relying_party",
		Status:        "passed",
		ExecutedTests: tests,
		Summary:       engine.Summary{Pass: len(tests)},
	}
	document := BuildDocument(Input{
		Report:  report,
		RawJSON: []byte(`{"status":"passed"}`),
		Metadata: Metadata{
			PipelineName:     "Complete FCAF validation",
			OrganizationName: "Test organization",
			WorkflowID:       "workflow-1",
			RunID:            "run-1",
			GeneratedAt:      time.Date(2026, time.August, 28, 0, 0, 0, 0, time.UTC),
			JSONFilename:     "fcaf-assessment.json",
		},
	})

	data, err := Render(context.Background(), document)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(data, []byte("%PDF-")))
	require.Greater(t, bytes.Count(data, []byte("/Type /Page")), 2)
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	return testPNGWithColor(t, color.RGBA{R: 49, G: 4, B: 255, A: 255})
}

func testPNGWithColor(t *testing.T, fill color.RGBA) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.Set(x, y, fill)
		}
	}
	var output bytes.Buffer
	require.NoError(t, png.Encode(&output, img))
	return output.Bytes()
}

func TestRenderEmbedsVisualEvidenceOfEveryTest(t *testing.T) {
	firstTestImages := []string{"shared.png", "a.png", "b.png", "c.png", "d.png", "empty.png"}
	images := make([]ImageAsset, 0, len(firstTestImages))
	for index, filename := range firstTestImages {
		// fpdf embeds byte-identical images once, so every screenshot gets its own color.
		red := []uint8{0, 40, 80, 120, 160, 200}[index]
		imageData, err := PrepareImage(testPNGWithColor(t, color.RGBA{
			R: red, G: 120, B: 200, A: 255,
		}))
		require.NoError(t, err)
		asset := ImageAsset{Filename: filename, Data: imageData}
		if filename == "empty.png" {
			asset.Data = nil
		}
		images = append(images, asset)
	}
	report := engine.Report{
		Status: "failed",
		ExecutedTests: []engine.ExecutedTest{
			{
				TestID:   "WS_RP_DM_AddressData_Emailaddress_PID_IETF-sd-jwt-vc_001",
				Status:   "failed",
				Outcome:  engine.TestOutcome{Status: "failed", Reason: "Email claim missing."},
				Evidence: []engine.ExecutedEvidence{{Name: "screens", Visual: firstTestImages}},
			},
			{
				TestID: "WS_RP_DM_AddressData_Emailaddress_PID_IETF-sd-jwt-vc_002",
				Status: "passed",
				Evidence: []engine.ExecutedEvidence{
					{Name: "screens", Visual: []string{"shared.png"}},
				},
			},
		},
	}
	metadata := Metadata{GeneratedAt: time.Date(2026, time.August, 28, 0, 0, 0, 0, time.UTC)}

	cited := map[string][]string{
		report.ExecutedTests[0].TestID: firstTestImages,
		report.ExecutedTests[1].TestID: {"shared.png"},
	}
	document := BuildDocument(Input{
		Report:   report,
		Images:   append(images, ImageAsset{Filename: "uncited.png", Data: images[1].Data}),
		Cited:    cited,
		Metadata: metadata,
	})
	require.Len(t, document.Categories, 1)
	tests := document.Categories[0].Groups[0].Tests
	require.Len(t, tests[0].Images, len(firstTestImages))
	require.Equal(t, []ImageAsset{images[0]}, tests[1].Images)
	withImages, err := Render(context.Background(), document)
	require.NoError(t, err)
	withoutImages, err := Render(
		context.Background(),
		BuildDocument(Input{Report: report, Metadata: metadata}),
	)
	require.NoError(t, err)

	// Five non-empty screenshots across a two-row grid (the shared one is registered
	// once); the empty one has nothing to embed.
	require.Equal(
		t,
		bytes.Count(withoutImages, []byte("/Subtype /Image"))+5,
		bytes.Count(withImages, []byte("/Subtype /Image")),
	)
	require.True(t, pdfHasBookmark(withImages, report.ExecutedTests[0].TestID))
	require.True(t, pdfHasBookmark(withImages, report.ExecutedTests[1].TestID))
}

func TestRenderHasNoEvidenceAppendices(t *testing.T) {
	report := engine.Report{
		ExecutedTests: []engine.ExecutedTest{{TestID: "WS_RP_IA_MainInteraction__003"}},
		Evidence: engine.EvidenceMap{
			"pipeline.a.outputs.visual_evidence": {Value: []any{"https://app.test/uncited.png"}},
		},
	}
	imageData, err := PrepareImage(testPNG(t))
	require.NoError(t, err)

	data, err := Render(context.Background(), BuildDocument(Input{
		Report: report,
		Images: []ImageAsset{{Filename: "uncited.png", Data: imageData}},
	}))

	require.NoError(t, err)
	require.False(t, pdfHasBookmark(data, "Evidence index"))
	require.False(t, pdfHasBookmark(data, "Unassigned visual artifacts"))
	withoutImages, err := Render(context.Background(), BuildDocument(Input{Report: report}))
	require.NoError(t, err)
	require.Equal(
		t,
		bytes.Count(withoutImages, []byte("/Subtype /Image")),
		bytes.Count(data, []byte("/Subtype /Image")),
	)
}

func TestRenderAddsWarningsSectionOnlyWhenNeeded(t *testing.T) {
	report := engine.Report{
		Status: "passed",
		ExecutedTests: []engine.ExecutedTest{
			{TestID: "WS_RP_IA_MainInteraction__003", Status: "passed"},
		},
	}

	clean, err := Render(context.Background(), BuildDocument(Input{Report: report}))
	require.NoError(t, err)
	require.False(t, pdfHasBookmark(clean, "Report warnings"))
	require.True(t, pdfHasBookmark(clean, "WS_RP_IA_MainInteraction__003"))

	warned, err := Render(context.Background(), BuildDocument(Input{
		Report: report,
		Warnings: []string{
			"visual evidence z.png was not stored",
			"load pipeline metadata: missing",
		},
	}))
	require.NoError(t, err)
	require.True(t, pdfHasBookmark(warned, "Report warnings"))
	require.Greater(
		t,
		bytes.Count(warned, []byte("/Type /Page\n")),
		bytes.Count(clean, []byte("/Type /Page\n")),
		"warnings get their own page",
	)
}

func TestRenderStopsWhenContextIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	data, err := Render(ctx, BuildDocument(Input{Report: engine.Report{
		ExecutedTests: []engine.ExecutedTest{{TestID: "WS_RP_IA_MainInteraction__003"}},
	}}))

	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "generate FCAF PDF")
	require.Nil(t, data)
}

func TestStatusLabelAndColor(t *testing.T) {
	green := [3]int{35, 126, 74}
	red := [3]int{181, 48, 48}
	amber := [3]int{164, 103, 16}
	grey := [3]int{99, 99, 109}
	purple := [3]int{74, 55, 168}

	tests := []struct {
		status    string
		wantLabel string
		wantColor [3]int
	}{
		{status: "pass", wantLabel: "Passed", wantColor: green},
		{status: " PASSED ", wantLabel: "Passed", wantColor: green},
		{status: "fail", wantLabel: "Failed", wantColor: red},
		{status: "Failed", wantLabel: "Failed", wantColor: red},
		{status: "error", wantLabel: "Error", wantColor: red},
		{status: "blocked", wantLabel: "Blocked", wantColor: amber},
		{status: "inconclusive", wantLabel: "Inconclusive", wantColor: amber},
		{status: "skipped", wantLabel: "Skipped", wantColor: grey},
		{status: "not_applicable", wantLabel: "Not applicable", wantColor: grey},
		{status: "not applicable", wantLabel: "Not applicable", wantColor: grey},
		{status: "", wantLabel: "Unknown", wantColor: purple},
		{status: "pending", wantLabel: "Pending", wantColor: purple},
	}

	for _, tc := range tests {
		t.Run(tc.status, func(t *testing.T) {
			label := statusLabel(tc.status)
			require.Equal(t, tc.wantLabel, label)
			red, green, blue := statusColor(label)
			require.Equal(t, tc.wantColor, [3]int{red, green, blue})
		})
	}
}

func TestWrapTokenBreaksLongIdentifiersAtUnderscores(t *testing.T) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Inter", "", interRegular)
	pdf.SetFont("Inter", "", 9)
	r := &renderer{pdf: pdf}
	const width = 40.0

	require.Equal(t, "", r.wrapToken("   ", width))
	require.Equal(t, "short_id", r.wrapToken("  short_id  ", width))

	const unbreakable = "averyveryverylongidentifierwithoutanyunderscoreseparators"
	require.Equal(t, unbreakable, r.wrapToken(unbreakable, width))

	const testID = "WS_RP_DM_AddressData_Emailaddress_PID_IETF-sd-jwt-vc_001"
	wrapped := r.wrapToken(testID, width)
	lines := strings.Split(wrapped, "\n")
	require.Greater(t, len(lines), 1)
	require.Equal(t, testID, strings.Join(lines, ""), "wrapping only inserts line breaks")
	for _, line := range lines[:len(lines)-1] {
		require.True(
			t,
			strings.HasSuffix(line, "_"),
			"line %q must break after an underscore",
			line,
		)
	}
	for _, line := range lines {
		if strings.Count(line, "_") > 1 {
			require.LessOrEqual(t, pdf.GetStringWidth(line), width, "line %q overflows", line)
		}
	}
}

// pdfHasBookmark reports whether the PDF outline contains title. Bookmarks are
// written as UTF-16BE strings because the report uses UTF-8 fonts.
func pdfHasBookmark(data []byte, title string) bool {
	encoded := make([]byte, 0, 2*len(title))
	for _, unit := range utf16.Encode([]rune(title)) {
		encoded = append(encoded, byte(unit>>8), byte(unit))
	}
	return bytes.Contains(data, encoded)
}

func TestRenderExplainsAJWTProofRun(t *testing.T) {
	require.Empty(t, credentialIssuerNote(engine.Report{}))
	report := engine.Report{
		Status:           "passed",
		CredentialIssuer: "jwt-proof",
		ExecutedTests: []engine.ExecutedTest{
			{TestID: "WS_RP_IA_MainInteraction__003", Status: "passed"},
		},
	}
	require.Contains(t, credentialIssuerNote(report), "issued every credential with JWT proof")
	_, err := Render(context.Background(), BuildDocument(Input{Report: report}))
	require.NoError(t, err)
}
