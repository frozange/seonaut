package routes

import (
	"strings"
	"testing"

	"github.com/stjudewashere/seonaut/internal/audit"
)

func TestSearchesKeepProperNames(t *testing.T) {
	ai := &audit.AIReport{
		Business: audit.Business{
			Offer:      "Maison de champagne qui présente ses cuvées.",
			Area:       "Aÿ, en Champagne. Bureau à Paris, en Île-de-France.",
			BrandTerms: []string{"Deutz", "Champagne Deutz", "Maison Deutz"},
		},
		Summary: "Votre champagne est installé à Aÿ. Ce qui distingue Deutz d'une autre maison reste flou, et la page Contact aussi. Le produit ecoFINISH manque.",
	}
	names := properNames(&audit.Result{AI: ai})
	for in, want := range map[string]string{
		"maison de champagne aÿ":       "maison de champagne Aÿ",
		"acheter champagne deutz":      "acheter champagne Deutz",
		"cave paris":                   "cave Paris",
		"cave île-de-france":           "cave Île-de-France",
		"piscine ecofinish":            "piscine ecoFINISH",
		"champagne house aÿ-champagne": "champagne house Aÿ-Champagne",
		"cave paris-sur-mer":           "cave Paris-sur-Mer",
		"buy champagne france":         "buy champagne France",
		"vendanges deutz aujourd hui":  "vendanges Deutz aujourd'hui",
		"cave-paris":                   "cave-paris",
		"contact cave":                 "contact cave",
		"agence PME":                   "agence PME",
	} {
		if got := withNames(in, names); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestReportWritesProperNamesInSearches(t *testing.T) {
	res := lotAResult()
	res.AI.Business = audit.Business{Area: "Aÿ, en Champagne.", BrandTerms: []string{"Deutz"}}
	res.AI.Conclusion = "La maison est installée à Aÿ."
	res.KeyPages = []audit.PageFacts{{URL: "https://ex.com/", Description: "Une maison de champagne fondée en 1838."}}
	res.AI.TargetQueries = []audit.TargetQuery{{Page: "https://ex.com/", Query: "maison de champagne aÿ", Alignment: "good"}}
	a := &audit.Audit{URL: "https://ex.com/", Lang: "fr", Result: res}
	out := renderFR(t, "audit_fragment", &fragmentView{Report: newReportView(a, "fr", true)})
	if !strings.Contains(out, "maison de champagne Aÿ") {
		i := strings.Index(out, "class=\"q\"")
		t.Errorf("the place name lost its capital: names %v, card %q", properNames(res), out[max(i, 0):min(max(i, 0)+200, len(out))])
	}
	if res.AI.TargetQueries[0].Query != "maison de champagne aÿ" {
		t.Error("the stored search was modified")
	}
}
