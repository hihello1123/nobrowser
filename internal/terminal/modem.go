package terminal

import (
	"fmt"
	"io"
	"time"
)

// PlayIntro clears the terminal and writes a retro dial-up modem connection sequence.
func PlayIntro(w io.Writer, theme Theme, stepDelay time.Duration) {
	_, _ = fmt.Fprint(w, theme.Clear())
	lines := []string{
		theme.Muted("ATZ"),
		theme.Muted("OK"),
		theme.Accent("ATDT 01410..."),
		theme.Success("CONNECT 56000 / V.90"),
	}
	for _, line := range lines {
		_, _ = fmt.Fprintf(w, "%s\r\n", line)
		if stepDelay > 0 {
			time.Sleep(stepDelay)
		}
	}
	_, _ = fmt.Fprint(w, "\r\n")
}

// PlayDisconnect writes a retro modem hang-up sequence and resets ANSI state.
func PlayDisconnect(w io.Writer, theme Theme) {
	_, _ = fmt.Fprintf(w, "\r\n%s\r\n%s\r\n%s",
		theme.Muted("ATH0"),
		theme.Error("NO CARRIER"),
		theme.Reset(),
	)
}
