package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/termtext"
)

func addDownloadFlags(cmd *cobra.Command) *download.Config {
	overrides := &download.Config{}
	cmd.Flags().StringVar(&overrides.Method, "download-method", "", "Download method: direct, accelerated, proxy, or environment")
	cmd.Flags().StringVar(&overrides.Prefix, "acceleration-prefix", "", "HTTP(S) prefix prepended to every complete GitHub URL in accelerated mode")
	cmd.Flags().StringVar(&overrides.ProxyURL, "download-proxy", "", "HTTP(S) or SOCKS5(H) proxy address for proxy mode")
	return overrides
}

func configuredDownload(cmd *cobra.Command, cfg, overrides download.Config) (download.Config, error) {
	if cmd.Flags().Changed("download-method") {
		cfg = cfg.WithMethod(overrides.Method)
	}
	if cmd.Flags().Changed("acceleration-prefix") {
		cfg.Prefix = overrides.Prefix
		if cfg.Method != download.MethodAccelerated {
			return download.Config{}, usageError{diag.New("diagnostic.cli.accelerationMethod", "--acceleration-prefix requires --download-method accelerated or saved accelerated settings")}
		}
	}
	if cmd.Flags().Changed("download-proxy") {
		if cfg.Method != download.MethodProxy {
			return download.Config{}, usageError{diag.New("diagnostic.cli.downloadProxyMethod", "--download-proxy requires --download-method proxy or saved proxy settings")}
		}
		cfg.ProxyURL = overrides.ProxyURL
	}
	cfg = (download.Config{}).WithRoute(cfg)
	if cfg.Method == download.MethodAccelerated && cfg.Prefix == "" {
		return download.Config{}, usageError{diag.New("diagnostic.cli.accelerationPrefixRequired", "provide a trusted mirror URL with --acceleration-prefix")}
	}
	if err := cfg.Validate(); err != nil {
		return download.Config{}, usageError{err}
	}
	return cfg, nil
}

// GeoData workers serialize progress callbacks before they reach the CLI.
type downloadProgress struct {
	out     io.Writer
	locale  i18n.Localizer
	tty     term.File
	visible bool
}

func newDownloadProgress(cmd *cobra.Command) *downloadProgress {
	d := &downloadProgress{out: cmd.ErrOrStderr(), locale: commandLocale(cmd)}
	if tty, ok := d.out.(term.File); ok && term.IsTerminal(tty.Fd()) && os.Getenv("TERM") != "dumb" {
		d.tty = tty
	}
	return d
}

func (d *downloadProgress) validationContext(ctx context.Context) context.Context {
	return mihomo.WithValidationProgress(ctx, func(p download.Progress) {
		if p.Detail == "" {
			d.finish()
			return
		}
		// A redirected validation log needs only the filename change.
		p.Sample = p.Sample || p.Total > 0 || p.Downloaded > 0
		d.show(p, d.locale.T("profiles.validation_download", p.Detail))
	})
}

func (d *downloadProgress) core(p download.Progress) {
	stage, detail := safe(p.Stage), d.locale.Detail(safe(p.Detail))
	line := d.locale.T("cli.install.progress_detail", stage, detail)
	switch {
	case p.FileStatus != "":
		line = d.locale.T("cli.install.progress_detail", stage, detail+" · "+d.locale.T("cli.install.file."+string(p.FileStatus)))
	case p.Total > 0 && (p.Stage == "download" || p.Stage == "geodata"):
		line = d.locale.T("cli.install.progress", stage, p.Downloaded, p.Total, p.BytesPerSecond, detail)
	case p.Downloaded > 0 && (p.Stage == "download" || p.Stage == "geodata"):
		line = d.locale.T("cli.install.progress_detail", stage, termtext.Bytes(p.Downloaded)+"  "+detail)
	}
	d.show(p, line)
}

func (d *downloadProgress) client(p download.Progress) {
	if p.Stage == "verify" {
		d.show(p, d.locale.T("client_update.verify"))
		return
	}
	d.show(p, d.locale.T("client_update.progress", float64(p.Downloaded)/(1<<20)))
}

func (d *downloadProgress) show(p download.Progress, line string) {
	line = safe(strings.TrimSpace(line))
	if d.tty != nil {
		width, _, err := term.GetSize(d.tty.Fd())
		if err == nil && width > 1 {
			d.draw(p, line, width)
			return
		}
	}
	// Keep stage changes and file outcomes in logs, not every byte sample.
	if p.Sample {
		return
	}
	d.finish()
	fmt.Fprintln(d.out, line)
}

func (d *downloadProgress) draw(p download.Progress, line string, width int) {
	if p.FileStatus == "" && (p.Stage == "download" || p.Stage == "geodata") && (p.Total > 0 || p.Downloaded > 0 || p.Sample) {
		label := d.locale.T("cli.install.downloading")
		if p.Stage == "geodata" {
			label = safe(p.Detail)
		}
		line = label + "  " + termtext.Bytes(p.Downloaded)
		if p.Total > 0 {
			line += " / " + termtext.Bytes(p.Total)
		}
		if p.BytesPerSecond > 0 || p.Sample {
			line += "  " + termtext.Rate(int64(p.BytesPerSecond))
		}
	}
	// Leave the last cell free so the next update never wraps onto another row.
	fmt.Fprint(d.out, "\r\x1b[2K", ansi.Truncate(line, width-1, "…"))
	d.visible = true
}

func (d *downloadProgress) finish() {
	if d.visible {
		fmt.Fprint(d.out, "\r\x1b[2K")
		d.visible = false
	}
}
