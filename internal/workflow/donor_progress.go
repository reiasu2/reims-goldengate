package workflow

import (
	"strings"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
)

type donorStage struct {
	step    goldengate.BuildStep
	percent int
	label   string
}

var donorStages = map[string]donorStage{
	"GG_STEP tools":                 {goldengate.StepPrepare, 35, "Building and checking donor tools"},
	"GG_STEP firmlink":              {goldengate.StepPrepare, 36, "Testing APFS firmlinks"},
	"GG_STEP bootstrap-inputs":      {goldengate.StepPrepare, 37, "Preparing bootstrap system and KDK inputs"},
	"GOLDENGATE_STAGE=bootstrap-kc": {goldengate.StepPrepare, 39, "Linking the bootstrap BootKC"},
	"GOLDENGATE_STAGE=final-make":   {goldengate.StepPrepare, 49, "Producing and verifying frozen inputs"},
	"GOLDENGATE_STAGE=stage-kit":    {goldengate.StepPrepare, 50, "Staging and validating the Golden Gate kit"},
	"GOLDENGATE_STAGE=assemble":     {goldengate.StepAssemble, 51, "Assembling the target disk"},
	"STEP layout":                   {goldengate.StepAssemble, 52, "Partitioning and formatting the target disk"},
	"STEP golden-system":            {goldengate.StepAssemble, 54, "Writing the macOS System volume"},
	"STEP group-volumes":            {goldengate.StepAssemble, 56, "Creating the APFS volume group"},
	"STEP golden-finalize":          {goldengate.StepAssemble, 58, "Preparing firmlinks and Intel drivers"},
	"STEP boot-and-esp":             {goldengate.StepAssemble, 59, "Preparing Preboot, Recovery and OpenCore"},
	"STEP hardware":                 {goldengate.StepAssemble, 60, "Applying the hardware overlay"},
	"STEP recipes":                  {goldengate.StepAssemble, 61, "Linking Boot/System KC and assembling Cryptex"},
	"STEP cache-build":              {goldengate.StepAssemble, 63, "Building and verifying the Cryptex cache"},
	"STEP cache-install":            {goldengate.StepAssemble, 65, "Installing the verified Cryptex cache"},
	"STEP snapshot":                 {goldengate.StepAssemble, 67, "Updating Preboot and sealing the System snapshot"},
	"STEP posts":                    {goldengate.StepAssemble, 68, "Applying post-install patches"},
	"STEP efi-bundle":               {goldengate.StepAssemble, 69, "Exporting the OpenCore EFI"},
}

type donorProgress struct {
	phase string
}

func (w *Workflow) donorBridgeProgress(op *operation, event goldengate.ProgressEvent) {
	percent := clampPercent(event.Percent)
	switch event.Step {
	case goldengate.StepDownload, goldengate.StepPrepare:
		w.updateProgress(op, goldengate.StepPrepare, 30+percent/5, event.Message, event.Message)
	case goldengate.StepAssemble:
		w.updateProgress(op, event.Step, 50+percent/4, event.Message, event.Message)
	case goldengate.StepUpload, goldengate.StepComplete:
		w.progress(op, goldengate.StepUpload, 75+percent/10, event.Message)
	}
}

func (p *donorProgress) logStage(line string) (donorStage, bool) {
	line = strings.TrimSpace(line)
	if phase, ok := strings.CutPrefix(line, "GOLDENGATE_STAGE="); ok {
		p.phase = phase
	}
	if p.phase == "bootstrap-make" {
		if rows, ok := strings.CutPrefix(line, "make "); ok {
			for row := range strings.SplitSeq(rows, ", ") {
				switch row {
				case "golden_gate_userspace":
					return donorStage{goldengate.StepPrepare, 38, "Preparing macOS 27 userspace"}, true
				case "darwin27_kernel":
					return donorStage{goldengate.StepPrepare, 38, "Preparing the Darwin 27 kernel"}, true
				}
			}
		}
	}
	stage, ok := donorStages[line]
	return stage, ok
}
