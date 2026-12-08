package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"uniclog.io/sonoryx/internal/appversion"
)

func main() {
	tag := flag.String("tag", "", "optional release tag to validate against the desktop version")
	wailsConfig := flag.String("wails-config", "", "optional Wails YAML template to render")
	out := flag.String("out", "build/config.generated.yml", "rendered Wails config destination")
	windowsInfo := flag.String("windows-info", "", "optional Windows VERSIONINFO JSON template to render")
	windowsInfoOut := flag.String("windows-info-out", "build/windows/info.generated.json", "rendered Windows VERSIONINFO destination")
	flag.Parse()
	if err := run(*tag, *wailsConfig, *out, *windowsInfo, *windowsInfoOut); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(appversion.ClientVersion)
}

func run(tag, wailsConfig, out, windowsInfo, windowsInfoOut string) error {
	if tag != "" && tag != "v"+appversion.ClientVersion {
		return fmt.Errorf("release tag %q does not match apps.desktop in version/version.json (%s)", tag, appversion.ClientVersion)
	}
	if wailsConfig != "" {
		if err := render("Wails config", wailsConfig, out); err != nil {
			return err
		}
	}
	if windowsInfo != "" {
		if err := render("Windows version info", windowsInfo, windowsInfoOut); err != nil {
			return err
		}
	}
	return nil
}

func render(name, templatePath, out string) error {
	sourcePath, err := filepath.Abs(templatePath)
	if err != nil {
		return err
	}
	outputPath, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	if sourcePath == outputPath || sameFile(sourcePath, outputPath) {
		return fmt.Errorf("generated %s must not overwrite its template", name)
	}
	source, err := os.ReadFile(templatePath)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	tmpl, err := template.New(name).Option("missingkey=error").Parse(string(source))
	if err != nil {
		return fmt.Errorf("parse %s template: %w", name, err)
	}
	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, struct{ ClientVersion string }{appversion.ClientVersion}); err != nil {
		return fmt.Errorf("render %s: %w", name, err)
	}
	previous, err := os.ReadFile(out)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read generated %s: %w", name, err)
	}
	if bytes.Equal(previous, rendered.Bytes()) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return fmt.Errorf("create generated %s directory: %w", name, err)
	}
	if err := os.WriteFile(out, rendered.Bytes(), 0644); err != nil {
		return fmt.Errorf("write generated %s: %w", name, err)
	}
	return nil
}

func sameFile(source, destination string) bool {
	sourceInfo, sourceErr := os.Stat(source)
	destinationInfo, destinationErr := os.Stat(destination)
	return sourceErr == nil && destinationErr == nil && os.SameFile(sourceInfo, destinationInfo)
}
