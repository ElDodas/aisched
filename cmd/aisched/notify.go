package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/eldodas/aisched/internal/config"
	"github.com/eldodas/aisched/internal/engine"
	"github.com/eldodas/aisched/internal/engine/plan"
	"github.com/eldodas/aisched/internal/model"
	"github.com/eldodas/aisched/internal/server"
)

// Avisos: los cuatro tipos de ARCHITECTURE.md §11 más el de capacidad perdiéndose.
// Techo duro de uno por hora: una herramienta que avisa de más se silencia.
const notifyGap = time.Hour

type note struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
	// Rank: menor es más importante. Si hay varios pendientes, sale solo el primero.
	Rank int `json:"rank"`

	creditKey string
	redeemAt  time.Time
}

type announcedRedemption struct {
	RedeemAt time.Time `json:"redeem_at"`
	SentAt   time.Time `json:"sent_at"`
}

// sentLog recuerda qué avisos ya se mandaron, para no repetirlos.
type sentLog struct {
	Sent      map[string]time.Time           `json:"sent"`
	Last      time.Time                      `json:"last"`
	Announced map[string]announcedRedemption `json:"announced,omitempty"`
}

func (log *sentLog) record(n *note, now time.Time) {
	log.Sent[n.Key], log.Last = now, now
	if !n.redeemAt.IsZero() {
		if log.Announced == nil {
			log.Announced = make(map[string]announcedRedemption)
		}
		log.Announced[n.creditKey] = announcedRedemption{RedeemAt: n.redeemAt, SentAt: now}
	}
}

func notifyCommand(now func() time.Time) *cobra.Command {
	var dry bool
	var maxWindows string
	cmd := &cobra.Command{
		Use:   "notify",
		Short: "Calcular el plan y mandar como mucho un aviso del sistema (para launchd)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := config.Load()
			if err != nil {
				return err
			}
			if err := applyMaxWindowsPerDay(cmd, &c, maxWindows); err != nil {
				return err
			}
			plans, err := buildPlans(cmd.Context(), c, now, "", options{mode: "adaptativo"})
			if err != nil {
				return err
			}
			path := filepath.Join(filepath.Dir(c.DB), "notified.json")
			at := now()
			log := loadSent(path, at)
			n := decideNote(at, plans, log)
			if n == nil {
				fmt.Fprintln(cmd.OutOrStdout(), "sin avisos pendientes")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s — %s\n", n.Title, n.Body)
			if dry {
				return nil
			}
			if err := sendNotification(cmd.Context(), n.Title, n.Body); err != nil {
				return err
			}
			log.record(n, now())
			return saveSent(path, log)
		},
	}
	cmd.Flags().BoolVar(&dry, "dry-run", false, "Mostrar el aviso sin mandarlo ni registrarlo")
	addMaxWindowsPerDayFlag(cmd, &maxWindows)
	return cmd
}

// decideNote elige el aviso más importante que no se haya mandado ya, respetando el techo.
func decideNote(now time.Time, plans []server.AccountPlan, log sentLog) *note {
	if !log.Last.IsZero() && now.Sub(log.Last) < notifyGap-time.Minute {
		return nil
	}
	var cands []note
	day := func(t time.Time) string {
		l := t.Local()
		return [...]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"}[l.Weekday()] + " " + l.Format("2 a las 15:04")
	}
	for _, ap := range plans {
		name := ap.Account.ID
		for _, event := range ap.Events {
			if age := now.Sub(event.ConfirmedAt); event.Type != engine.EarlyReset || age < 0 || age >= 24*time.Hour {
				continue
			}
			provider := "Claude"
			if event.Provider == model.Codex {
				provider = "Codex"
			}
			cands = append(cands, note{
				Key:   fmt.Sprintf("%s/%s/%s", event.Type, name, event.CapturedAt.UTC().Format(time.RFC3339Nano)),
				Title: name + ": reinicio semanal anticipado",
				Body:  provider + " ha reiniciado la semana antes de tiempo. El plan cambia.",
				Rank:  2,
			})
		}
		r := ap.Report
		if r == nil {
			continue
		}
		// Capacidad perdiéndose: una vez por semana, en las últimas 12 h, si es relevante.
		if r.Week.Started && r.Week.Lost >= 10 && r.Week.ResetsAt.Sub(now) <= 12*time.Hour && r.Week.ResetsAt.After(now) {
			cands = append(cands, note{
				// Al minuto, con margen: las fuentes dan 03:59:59 o 04:00:00 para el mismo
				// reinicio, y redondear a 10 min fallaba cuando caía cerca de xx:x5.
				Key:   fmt.Sprintf("lost/%s/%d", name, r.Week.ResetsAt.Add(30*time.Second).Truncate(time.Minute).Unix()),
				Title: name + ": se pierden ~" + fmt.Sprintf("%.0f", r.Week.Lost) + " puntos",
				Body:  fmt.Sprintf("La semana se reinicia a las %s. Aún caben ~%.0f puntos.", r.Week.ResetsAt.Round(time.Minute).Local().Format("15:04"), r.Week.Reachable),
				Rank:  1,
			})
		}
		// El ordinal cuenta desde el último uso. Al consumirse el primero, los
		// restantes conservan su clave aunque baje resets_left.
		ordinals := make(map[string]int)
		for _, c := range r.Credits {
			ordinals[creditExpiryKey(c)]++
		}
		for _, c := range r.Credits {
			credit := creditExpiryKey(c)
			id := fmt.Sprintf("%s/%s/%d", name, credit, ordinals[credit])
			ordinals[credit]--
			if c.Status == plan.Unsalvable {
				cands = append(cands, note{Key: "closed/" + id, Title: name + ": reinicio sin salvar",
					Body: "Ya no da tiempo a aprovechar «" + c.Title + "». Deja de recordarse.", Rank: 5})
				continue
			}
			if previous := log.Announced[id].RedeemAt; !previous.IsZero() && !c.RedeemAt.IsZero() &&
				previous.Sub(c.RedeemAt) > 12*time.Hour && now.Before(c.UsefulExpiry) {
				cands = append(cands, note{Key: "advance/" + id, Title: name + ": se adelanta el canje",
					Body: fmt.Sprintf("El plan cambia: canjea el %s (antes estaba previsto para el %s).", day(c.RedeemAt), day(previous)),
					Rank: -1, creditKey: id, redeemAt: c.RedeemAt})
			}
			// Aviso principal: el día en que toca empezar a gastar.
			if !c.LatestStart.IsZero() && !now.Before(c.LatestStart.Add(-24*time.Hour)) && now.Before(c.UsefulExpiry) {
				body := fmt.Sprintf("Para aprovechar el reinicio, llega al 100 %% y canjéalo antes del %s. Último arranque: %s.", day(c.UsefulExpiry), day(c.LatestStart))
				if !c.RedeemAt.IsZero() {
					body += fmt.Sprintf(" Plan: canjear el %s.", day(c.RedeemAt))
				}
				cands = append(cands, note{Key: "start/" + id, Title: name + ": empieza a gastar hoy",
					Body: body, Rank: 2, creditKey: id, redeemAt: c.RedeemAt})
			}
			// Momento de canjear.
			if !c.RedeemAt.IsZero() && !now.Before(c.RedeemAt) && now.Before(c.UsefulExpiry) {
				cands = append(cands, note{Key: "redeem/" + id, Title: name + ": canjea el reinicio",
					Body: fmt.Sprintf("Toca canjearlo ya; sirve hasta el %s.", day(c.UsefulExpiry)),
					Rank: 0, creditKey: id, redeemAt: c.RedeemAt})
			}
			// Recordatorios de red de seguridad. Solo el de plazo más corto que ya toque: si el
			// reinicio aparece tarde, no se manda «en 8 días» cuando quedan dos. El título
			// dice el tiempo que queda de verdad.
			if left := c.UsefulExpiry.Sub(now); left > 0 {
				for _, lead := range []time.Duration{24 * time.Hour, 4 * 24 * time.Hour, 8 * 24 * time.Hour} {
					if left > lead {
						continue
					}
					cands = append(cands, note{Key: fmt.Sprintf("remind%d/%s", int(lead.Hours()), id),
						Title: name + ": reinicio en " + leadText(left),
						Body:  fmt.Sprintf("«%s» sirve hasta el %s. Plan: canjear el %s.", c.Title, day(c.UsefulExpiry), day(c.RedeemAt)),
						Rank:  3 + int(math.Min(1, lead.Hours()/100)), creditKey: id, redeemAt: c.RedeemAt})
					break
				}
			}
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Rank < cands[j].Rank })
	for _, c := range cands {
		// Un nuevo adelanto se deduplica contra la última fecha comunicada.
		if _, done := log.Sent[c.Key]; !done || strings.HasPrefix(c.Key, "advance/") {
			n := c
			return &n
		}
	}
	return nil
}

func creditExpiryKey(c plan.Credit) string {
	return c.ID + "/" + c.DeclaredExpiry.UTC().Format(time.RFC3339Nano)
}

func leadText(d time.Duration) string {
	if d <= 36*time.Hour {
		return fmt.Sprintf("%d h", max(1, int(d.Round(time.Hour).Hours())))
	}
	return fmt.Sprintf("%d días", int(d.Hours()/24))
}

func loadSent(path string, now time.Time) sentLog {
	log := sentLog{Sent: map[string]time.Time{}}
	b, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(b, &log)
	}
	if log.Sent == nil {
		log.Sent = map[string]time.Time{}
	}
	// Olvidar avisos de hace más de 60 días.
	cutoff := now.Add(-60 * 24 * time.Hour)
	for k, t := range log.Sent {
		if t.Before(cutoff) {
			delete(log.Sent, k)
		}
	}
	for k, notice := range log.Announced {
		if notice.SentAt.Before(cutoff) {
			delete(log.Announced, k)
		}
	}
	return log
}

func saveSent(path string, log sentLog) error {
	b, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// sendNotification usa el centro de notificaciones de macOS. Los textos van como
// argumentos de AppleScript, nunca interpolados en el código.
func sendNotification(ctx context.Context, title, body string) error {
	script := `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script, title, body)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("osascript failed: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return err
	}
	return nil
}
