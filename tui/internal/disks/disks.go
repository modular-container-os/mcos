// Package disks lists the disks the system can be installed on, from lsblk's
// JSON output, and tells what is on them already.
package disks

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// lsblkColumns are the columns List asks lsblk for; Parse expects them.
const lsblkColumns = "PATH,TYPE,SIZE,MODEL,SERIAL,TRAN,RO,RM,PTTYPE,FSTYPE,LABEL,PARTLABEL,PARTTYPENAME"

// Partition is a partition (or other child device) of a disk.
type Partition struct {
	Path      string
	Size      uint64
	FSType    string
	Label     string
	PartLabel string
	PartType  string // partition type name, e.g. "EFI System"
}

// Disk is a whole disk with what lsblk knows about its contents.
type Disk struct {
	Path       string
	Size       uint64
	Model      string
	Serial     string
	Tran       string // transport: sata, nvme, usb, ...
	ReadOnly   bool
	Removable  bool
	PTType     string // partition table: gpt, dos
	FSType     string // file system on the whole disk (no partition table)
	Label      string
	Partitions []Partition

	// MCOS is true when a Modular Container OS installation was found
	// (its root or /usr partition labels); MCOSVersion is the newest
	// version found on the /usr partitions, if any.
	MCOS        bool
	MCOSVersion string
}

// State is what the installer found on a disk.
type State int

const (
	Empty     State = iota // no partition table, partitions or signatures
	HasData                // partitions or file systems
	Installed              // a Modular Container OS installation
)

// State tells what is on the disk.
func (d Disk) State() State {
	switch {
	case d.MCOS:
		return Installed
	case d.PTType != "" || d.FSType != "" || len(d.Partitions) > 0:
		return HasData
	default:
		return Empty
	}
}

// Tag is a short description of the disk's contents for the disk list.
func (d Disk) Tag() string {
	switch d.State() {
	case Installed:
		if d.MCOSVersion != "" {
			return "MCOS " + d.MCOSVersion
		}
		return "MCOS"
	case HasData:
		switch n := len(d.Partitions); {
		case n == 1:
			return "1 partition"
		case n > 1:
			return fmt.Sprintf("%d partitions", n)
		case d.FSType != "":
			return d.FSType
		default:
			return "partition table"
		}
	default:
		return "empty"
	}
}

// Name is the model of the disk, or "disk".
func (d Disk) Name() string {
	if d.Model != "" {
		return d.Model
	}
	return "disk"
}

// lsblk prints booleans as true/false (util-linux >= 2.33) or "0"/"1", and
// with -b sizes as numbers (or strings in old versions).
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	*b = flexBool(s == "true" || s == "1")
	return nil
}

type flexUint uint64

func (u *flexUint) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "" || s == "null" {
		*u = 0
		return nil
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return fmt.Errorf("size %q: %w", s, err)
	}
	*u = flexUint(v)
	return nil
}

type device struct {
	Path         string   `json:"path"`
	Type         string   `json:"type"`
	Size         flexUint `json:"size"`
	Model        string   `json:"model"`
	Serial       string   `json:"serial"`
	Tran         string   `json:"tran"`
	RO           flexBool `json:"ro"`
	RM           flexBool `json:"rm"`
	PTType       string   `json:"pttype"`
	FSType       string   `json:"fstype"`
	Label        string   `json:"label"`
	PartLabel    string   `json:"partlabel"`
	PartTypeName string   `json:"parttypename"`
	Children     []device `json:"children"`
}

// List runs lsblk and returns all disks (see Parse).
func List(imageID string) ([]Disk, error) {
	out, err := exec.Command("lsblk", "--json", "--tree", "--bytes", "--paths", "--output", lsblkColumns).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("lsblk: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("lsblk: %w", err)
	}
	return Parse(out, imageID)
}

// Parse reads the output of "lsblk --json --tree --bytes --paths --output
// <lsblkColumns>" and returns its disks (TYPE disk) with their partitions
// (children of TYPE part; others, like the LVM volumes of a whole-disk PV,
// are left out), classified for the image ID (IMAGE_ID of os-release, e.g.
// "MCOS").
func Parse(data []byte, imageID string) ([]Disk, error) {
	var doc struct {
		BlockDevices []device `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("lsblk output: %w", err)
	}
	var disks []Disk
	for _, dev := range doc.BlockDevices {
		if dev.Type != "disk" {
			continue
		}
		d := Disk{
			Path:      dev.Path,
			Size:      uint64(dev.Size),
			Model:     strings.TrimSpace(dev.Model),
			Serial:    strings.TrimSpace(dev.Serial),
			Tran:      dev.Tran,
			ReadOnly:  bool(dev.RO),
			Removable: bool(dev.RM),
			PTType:    dev.PTType,
			FSType:    dev.FSType,
			Label:     dev.Label,
		}
		for _, c := range dev.Children {
			if c.Type != "part" {
				continue
			}
			d.Partitions = append(d.Partitions, Partition{
				Path:      c.Path,
				Size:      uint64(c.Size),
				FSType:    c.FSType,
				Label:     c.Label,
				PartLabel: c.PartLabel,
				PartType:  c.PartTypeName,
			})
		}
		classify(&d, imageID)
		disks = append(disks, d)
	}
	return disks, nil
}

// classify looks for the partition labels of an installation
// (usr/lib/repart.d: root "%M-root", /usr "%M_%A", its verity "%M_%A_verity"
// and "%M_%A_verity_sig").
func classify(d *Disk, imageID string) {
	if imageID == "" {
		return
	}
	usr := regexp.MustCompile("^" + regexp.QuoteMeta(imageID) + "_(.+)$")
	for _, p := range d.Partitions {
		if p.PartLabel == imageID+"-root" {
			d.MCOS = true
			continue
		}
		m := usr.FindStringSubmatch(p.PartLabel)
		if m == nil || strings.HasSuffix(m[1], "_verity") || strings.HasSuffix(m[1], "_verity_sig") {
			continue
		}
		d.MCOS = true
		if d.MCOSVersion == "" || compareVersions(m[1], d.MCOSVersion) > 0 {
			d.MCOSVersion = m[1]
		}
	}
}

// compareVersions compares dotted versions numerically where it can
// ("0.10.0" > "0.9.1").
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y string
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil && xn != yn:
			if xn < yn {
				return -1
			}
			return 1
		case (xerr != nil || yerr != nil) && x != y:
			return strings.Compare(x, y)
		}
	}
	return 0
}

// Candidates are the disks that can be installed on: not in exclude (device
// paths, symlinks are resolved), writable and not empty (0 bytes, like a card
// reader without a card).
func Candidates(all []Disk, exclude []string) []Disk {
	skip := map[string]bool{}
	for _, e := range exclude {
		if e == "" {
			continue
		}
		skip[e] = true
		if r, err := filepath.EvalSymlinks(e); err == nil {
			skip[r] = true
		}
	}
	var out []Disk
	for _, d := range all {
		if skip[d.Path] || d.ReadOnly || d.Size == 0 {
			continue
		}
		out = append(out, d)
	}
	return out
}

// HumanSize formats a size like lsblk does (base 1024, one decimal):
// "16G", "931.5G".
func HumanSize(b uint64) string {
	const units = "BKMGTPE"
	v := float64(b)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	s := strconv.FormatFloat(v, 'f', 1, 64)
	s = strings.TrimSuffix(s, ".0")
	if i == 0 {
		return s + "B"
	}
	return s + string(units[i])
}
