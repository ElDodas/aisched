package plan

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eldodas/aisched/internal/model"
)

// adviceCase fija, para una rama del consejo, el texto exacto de Why y las razones. Why es
// el que imprimen la salida de texto y la app de barra de menús: no puede cambiar. Los Why
// esperados se capturaron del binario anterior a C-22.
type adviceCase struct {
	name    string
	advice  func() Advice
	why     string
	reasons []string
}

func TestAdviceReasonsAreSentencesAndWhyIsUnchanged(t *testing.T) {
	now := at("2026-12-10 10:00")
	p := Params{Location: madrid}
	p.WindowsPerDay = 2
	salvable := func(redeem, useful, latest time.Time) []Credit {
		return []Credit{{Status: Salvable, RedeemAt: redeem, UsefulExpiry: useful, LatestStart: latest}}
	}
	done := func(v float64) *float64 { return &v }
	direct := func(st State, r Report) func() Advice {
		return func() Advice { return advise(st, r, p) }
	}
	started := State{Now: now, WeeklyStarted: true, WeeklyUsed: 40}

	cases := []adviceCase{
		{name: "1 semana agotada: canjear ya",
			advice: direct(State{Now: now, WeeklyStarted: true, WeeklyUsed: 100},
				Report{Credits: salvable(now, at("2026-12-12 16:37"), time.Time{})}),
			why: "La semana está agotada y el reinicio sirve hasta el sábado 12 a las 16:37. Cada hora que esperes es tiempo muerto.",
			reasons: []string{"La semana está agotada y el reinicio sirve hasta el sábado 12 a las 16:37.",
				"Cada hora que esperes es tiempo muerto."},
		},
		{name: "2 capacidad perdiéndose",
			advice: direct(State{Now: now, WeeklyStarted: true, WeeklyUsed: 70},
				Report{Week: Week{Started: true, Lost: 10, Reachable: 20, ResetsAt: at("2026-12-10 15:00")}}),
			why: "La semana va al 70,0 % y se reinicia a las 15:00. Caben ~20 puntos más; el resto ya no da tiempo.",
			reasons: []string{"La semana va al 70,0 % y se reinicia a las 15:00.",
				"Caben ~20 puntos más; el resto ya no da tiempo."},
		},
		{name: "3 último momento para empezar a gastar",
			advice: direct(started,
				Report{Credits: salvable(at("2026-12-11 12:09"), at("2026-12-11 16:00"), at("2026-12-10 13:00"))}),
			why:     "Para llegar al 100 % antes del viernes 11 a las 16:00 tienes que empezar como tarde el jueves 10 a las 13:00.",
			reasons: []string{"Para llegar al 100 % antes del viernes 11 a las 16:00 tienes que empezar como tarde el jueves 10 a las 13:00."},
		},
		{name: "4 ventana corta agotada",
			advice: direct(State{Now: now, WeeklyStarted: true, WeeklyUsed: 40,
				Session: Session{Started: true, UsedPercent: 100, ResetsAt: at("2026-12-10 12:30")}}, Report{}),
			why:     "La ventana de 5 h está agotada; a esa hora se abre la siguiente.",
			reasons: []string{"La ventana de 5 h está agotada; a esa hora se abre la siguiente."},
		},
		{name: "5 objetivo pendiente con una ventana",
			advice:  direct(started, Report{Today: Today{Target: 16, Slots: make([]Slot, 1)}}),
			why:     "Hoy cabe 1 ventana.",
			reasons: []string{"Hoy cabe 1 ventana."},
		},
		{name: "5 objetivo pendiente con varias ventanas",
			advice:  direct(started, Report{Today: Today{Target: 32, Done: done(4), Slots: make([]Slot, 2)}}),
			why:     "Hoy caben 2 ventanas.",
			reasons: []string{"Hoy caben 2 ventanas."},
		},
		{name: "5 objetivo pendiente con un reinicio que canjear",
			advice: direct(started, Report{Today: Today{Target: 32, Slots: make([]Slot, 2)},
				Credits: salvable(at("2026-12-11 12:09"), at("2026-12-12 16:37"), at("2026-12-11 20:00"))}),
			why: "Llegando al 100 % el viernes 11 a las 12:09 canjeas el reinicio antes del sábado 12 a las 16:37.",
			reasons: []string{"Llegas al 100 % el viernes 11 a las 12:09.",
				"El canje sirve hasta el sábado 12 a las 16:37."},
		},
		{name: "5 objetivo pendiente apretando",
			advice: direct(started, Report{Today: Today{Target: 48, Slots: make([]Slot, 3)},
				Week: Week{Started: true, Stretch: true, StretchGain: 12, ResetsAt: at("2026-12-15 04:00")}}),
			why: "Hacen falta 3 sesiones hoy: a ritmo normal se perderían ~12 puntos. Hoy caben 3 ventanas.",
			reasons: []string{"Hacen falta 3 sesiones hoy: a ritmo normal se perderían ~12 puntos.",
				"Hoy caben 3 ventanas."},
		},
		{name: "5 objetivo pendiente apretando con un reinicio que canjear",
			advice: direct(started, Report{Today: Today{Target: 48, Slots: make([]Slot, 3)},
				Week:    Week{Started: true, Stretch: true, StretchGain: 12, ResetsAt: at("2026-12-15 04:00")},
				Credits: salvable(at("2026-12-11 12:09"), at("2026-12-12 16:37"), at("2026-12-11 20:00"))}),
			why: "Hacen falta 3 sesiones hoy: a ritmo normal se perderían ~12 puntos. " +
				"Llegando al 100 % el viernes 11 a las 12:09 canjeas el reinicio antes del sábado 12 a las 16:37.",
			reasons: []string{"Hacen falta 3 sesiones hoy: a ritmo normal se perderían ~12 puntos.",
				"Llegas al 100 % el viernes 11 a las 12:09.",
				"El canje sirve hasta el sábado 12 a las 16:37."},
		},
		{name: "6 semana sin empezar",
			advice:  direct(State{Now: now}, Report{}),
			why:     "El reloj semanal no corre hasta el primer uso; no se está perdiendo nada.",
			reasons: []string{"El reloj semanal no corre hasta el primer uso; no se está perdiendo nada."},
		},
		{name: "7 sin sesiones previstas hoy",
			advice:  direct(started, Report{}),
			why:     "El plan reparte el saldo entre los días que quedan hasta el reinicio.",
			reasons: []string{"El plan reparte el saldo entre los días que quedan hasta el reinicio."},
		},
		{name: "8 objetivo de hoy cumplido",
			advice:  direct(started, Report{Today: Today{Target: 16, Done: done(16), Slots: make([]Slot, 1)}}),
			why:     "Gastar más hoy no adelanta nada: el límite de ventanas del día ya está cubierto.",
			reasons: []string{"Gastar más hoy no adelanta nada: el límite de ventanas del día ya está cubierto."},
		},
		{name: "Analyze añade el valor apretando y a ritmo normal",
			advice: func() Advice {
				p := Defaults(model.Codex, madrid)
				st := State{Now: at("2026-12-03 09:00"), WeeklyStarted: true,
					WeeklyUsed: 65, WeeklyReset: at("2026-12-06 04:00")}
				st.Credits = []model.ResetCredit{credit("c1", model.Codex, st.Now.Add(-time.Hour), st.WeeklyReset.Add(time.Hour))}
				return Analyze(st, p).Advice
			},
			why: "Para llegar al 100 % antes del domingo 6 a las 04:00 tienes que empezar como tarde el jueves 3 a las 13:03. " +
				"Apretando salvas ~96 de 100 puntos del reinicio «c1»; a tu ritmo normal, ~16.",
			reasons: []string{"Para llegar al 100 % antes del domingo 6 a las 04:00 tienes que empezar como tarde el jueves 3 a las 13:03.",
				"Apretando salvas ~96 de 100 puntos del reinicio «c1»; a tu ritmo normal, ~16."},
		},
		{name: "Analyze añade el valor a ritmo normal",
			advice: func() Advice {
				p := Defaults(model.Claude, madrid)
				p.PointsPerWindow = 19.1
				p.WindowsPerDay = p.MaxWindowsPerDay
				p.WeekendMode = WeekendNever
				st := State{
					Now: at("2026-12-10 04:26"), WeeklyStarted: true, WeeklyUsed: 2.1,
					WeeklyReset: at("2026-12-17 04:00"),
					Session:     Session{Started: true, UsedPercent: 15.4, ResetsAt: at("2026-12-10 09:00")},
				}
				st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), at("2026-12-10 23:00"))}
				return Analyze(st, p).Advice
			},
			// Canje parcial: C-23 cambia Why y Reasons a propósito. El texto anterior decía
			// «Llegando al 100 % el jueves 10 a las 23:00 canjeas el reinicio antes del
			// jueves 10 a las 23:00», que era falso: se llega al ~56 %. El canje pasa a las
			// 22:45 por el margen ante la caducidad; el valor redondeado no cambia.
			why: "Llegarás al ~56 % el jueves 10 a las 22:45. " +
				"Canjea antes del jueves 10 a las 23:00, aunque no hayas llegado al 100 %. " +
				"A tu ritmo normal salvas ~56 de 100 puntos del reinicio «c1».",
			reasons: []string{"Llegarás al ~56 % el jueves 10 a las 22:45.",
				"Canjea antes del jueves 10 a las 23:00, aunque no hayas llegado al 100 %.",
				"A tu ritmo normal salvas ~56 de 100 puntos del reinicio «c1»."},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := c.advice()
			if a.Why != c.why {
				t.Fatalf("why = %q, want %q", a.Why, c.why)
			}
			if !reflect.DeepEqual(a.Reasons, c.reasons) {
				t.Fatalf("reasons = %#v, want %#v", a.Reasons, c.reasons)
			}
			for _, reason := range a.Reasons {
				assertSentence(t, reason)
			}
		})
	}
}

// assertSentence comprueba que s empieza en mayúscula y termina en punto.
func assertSentence(t *testing.T, s string) {
	t.Helper()
	first, _ := utf8.DecodeRuneInString(s)
	if !unicode.IsUpper(first) || len(s) < 2 || s[len(s)-1] != '.' {
		t.Fatalf("reason %q is not a complete sentence", s)
	}
}

// C-23: caso real de personal-claude el 2026-12-10. Un reinicio caduca a las 23:00 y no da
// tiempo a llegar al 100 %. El consejo decía «Llegando al 100 % el jueves 10 a las 23:00
// canjeas el reinicio antes del jueves 10 a las 23:00».
func TestPartialRedemptionAdviceTellsTheTruth(t *testing.T) {
	expiry := at("2026-12-10 23:00")
	afternoon := State{
		// Lectura de las 16:26: semana al 38 %, sesión al 94,6 % hasta las 21:00.
		Now: at("2026-12-10 16:26"), WeeklyStarted: true, WeeklyUsed: 38,
		WeeklyReset: at("2026-12-17 04:00"),
		Session:     Session{Started: true, UsedPercent: 94.6, ResetsAt: at("2026-12-10 21:00")},
	}
	morning := State{
		// Lectura de las 04:26 de TestCreditPacingReportsBothEstimatesOnExpiryDay.
		Now: at("2026-12-10 04:26"), WeeklyStarted: true, WeeklyUsed: 2.1,
		WeeklyReset: at("2026-12-17 04:00"),
		Session:     Session{Started: true, UsedPercent: 15.4, ResetsAt: at("2026-12-10 09:00")},
	}
	claude := func(points float64, restarts bool) Params {
		p := Defaults(model.Claude, madrid)
		p.PointsPerWindow, p.RedeemRestartsWeek = points, restarts
		return p
	}
	cases := []struct {
		name string
		st   State
		p    Params
	}{
		{"tarde, ratio observado", afternoon, claude(13.548387096774192, false)},
		{"tarde, canjear reinicia la semana", afternoon, claude(13.548387096774192, true)},
		{"madrugada, apretando", morning, claude(19.1, false)},
	}
	reach := regexp.MustCompile(`^Llegarás al ~(\d+) % el (.+)\.$`)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := tc.st
			st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), expiry)}
			r := Analyze(st, tc.p)
			c := r.Credits[0]
			if !c.Early || c.Value >= 100 || c.Status == Unsalvable {
				t.Fatalf("credit = %+v, want a partial redemption", c)
			}
			if limit := c.DeclaredExpiry.Add(-partialRedeemMargin); c.RedeemAt.After(limit) {
				t.Fatalf("redeem at %v, want no later than %v", c.RedeemAt.In(madrid), limit.In(madrid))
			}
			if !c.UsefulExpiry.Equal(expiry) {
				t.Fatalf("useful expiry = %v, want the declared expiry", c.UsefulExpiry.In(madrid))
			}
			if len(r.Calendar.Redeems) == 0 || !r.Calendar.Redeems[0].Equal(c.RedeemAt) {
				t.Fatalf("calendar redeems = %v, credit redeems at %v", r.Calendar.Redeems, c.RedeemAt)
			}
			for _, s := range r.Calendar.Slots {
				if s.Start.Before(c.RedeemAt) && s.Start.Add(r.Params.fillDuration(s.Points)).After(c.RedeemAt.Add(time.Second)) {
					t.Fatalf("slot %+v keeps spending after the redemption at %v", s, c.RedeemAt.In(madrid))
				}
			}
			a := r.Advice
			if a.Why != strings.Join(a.Reasons, " ") {
				t.Fatalf("why = %q is not the union of %q", a.Why, a.Reasons)
			}
			for _, reason := range a.Reasons {
				assertSentence(t, reason)
				if strings.Contains(reason, "Llegas al 100 %") || strings.Contains(reason, "Llegando al 100 %") {
					t.Fatalf("reason %q says the week reaches 100 %%", reason)
				}
			}
			m := reach.FindStringSubmatch(a.Reasons[0])
			if m == nil {
				t.Fatalf("reasons = %q, want the forecast percentage first", a.Reasons)
			}
			// El plan que se muestra es el del ritmo recomendado: apretando, si hace falta.
			if want := fmt.Sprintf("%.0f", c.ValueAtCeiling); m[1] != want {
				t.Fatalf("reason %q, want ~%s %% (value at ceiling %.2f)", a.Reasons[0], want, c.ValueAtCeiling)
			}
			if m[2] == "jueves 10 a las 23:00" {
				t.Fatalf("reason %q presents the expiry as the moment of arrival", a.Reasons[0])
			}
			if want := "Canjea antes del jueves 10 a las 23:00, aunque no hayas llegado al 100 %."; a.Reasons[1] != want {
				t.Fatalf("reasons = %q, want %q second", a.Reasons, want)
			}
		})
	}
	// En el caso real los dos valores coinciden: el texto dice lo mismo que value.
	st := afternoon
	st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), expiry)}
	r := Analyze(st, claude(13.548387096774192, false))
	c := r.Credits[0]
	want := fmt.Sprintf("Llegarás al ~%.0f %% el jueves 10 a las 22:45.", c.Value)
	if c.Value != c.ValueAtCeiling || r.Advice.Reasons[0] != want {
		t.Fatalf("credit = %+v, reasons = %q, want %q first", c, r.Advice.Reasons, want)
	}
}

// C-26: la web lee `early` del JSON de /api/plan para no escribir «al llegar al 100 %» junto
// a un canje parcial. Value < 100 no basta: un canje que llega al 100 % también puede salvar
// menos de 100. Un canje completo no lleva el campo.
func TestCreditJSONMarksEarlyRedemption(t *testing.T) {
	base := State{
		Now: at("2026-12-10 16:26"), WeeklyStarted: true, WeeklyUsed: 38,
		WeeklyReset: at("2026-12-17 04:00"),
		Session:     Session{Started: true, UsedPercent: 94.6, ResetsAt: at("2026-12-10 21:00")},
	}
	p := Defaults(model.Claude, madrid)
	p.PointsPerWindow = 13.548387096774192
	for _, tc := range []struct {
		name   string
		expiry time.Time
		early  bool
	}{
		{"parcial", at("2026-12-10 23:00"), true},
		{"completo", at("2026-12-31 23:00"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := base
			st.Credits = []model.ResetCredit{credit("c1", model.Claude, st.Now.Add(-time.Hour), tc.expiry)}
			c := Analyze(st, p).Credits[0]
			if c.Early != tc.early || c.Status == Unsalvable || c.RedeemAt.IsZero() {
				t.Fatalf("credit = %+v, want early = %v", c, tc.early)
			}
			b, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), `"early":true`) != tc.early {
				t.Fatalf("json = %s, want early = %v", b, tc.early)
			}
			if !tc.early && strings.Contains(string(b), `"early"`) {
				t.Fatalf("json = %s, a full redemption must omit early", b)
			}
		})
	}
}
