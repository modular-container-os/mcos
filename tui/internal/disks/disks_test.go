package disks

import (
	"os"
	"testing"
)

func load(t *testing.T, name string) []Disk {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(data, "MCOS")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func paths(ds []Disk) []string {
	var p []string
	for _, d := range ds {
		p = append(p, d.Path)
	}
	return p
}

func TestCandidatesBlank(t *testing.T) {
	all := load(t, "blank.json")
	// sr0 is TYPE rom: not a disk at all
	if got := paths(all); len(got) != 4 {
		t.Fatalf("disks = %v, want sda sdb sdc sdd", got)
	}
	// medium excluded, read-only sdc and 0-byte sdd hidden
	got := Candidates(all, []string{"/dev/sdb"})
	if len(got) != 1 || got[0].Path != "/dev/sda" {
		t.Fatalf("candidates = %v, want [/dev/sda]", paths(got))
	}
	d := got[0]
	if d.State() != Empty || d.Tag() != "empty" {
		t.Errorf("sda state %v tag %q, want empty", d.State(), d.Tag())
	}
	if d.Model != "QEMU HARDDISK" {
		t.Errorf("model %q not trimmed", d.Model)
	}
}

func TestClassifyMixed(t *testing.T) {
	ds := Candidates(load(t, "mixed.json"), []string{"/dev/sdb"})
	byPath := map[string]Disk{}
	for _, d := range ds {
		byPath[d.Path] = d
	}
	if len(ds) != 4 {
		t.Fatalf("candidates = %v", paths(ds))
	}

	mcos := byPath["/dev/sda"]
	if mcos.State() != Installed || mcos.MCOSVersion != "0.10.0" || mcos.Tag() != "MCOS 0.10.0" {
		t.Errorf("sda: state %v version %q tag %q, want installed 0.10.0", mcos.State(), mcos.MCOSVersion, mcos.Tag())
	}
	if len(mcos.Partitions) != 8 {
		t.Errorf("sda partitions = %d, want 8", len(mcos.Partitions))
	}

	win := byPath["/dev/nvme0n1"]
	if win.State() != HasData || win.Tag() != "3 partitions" {
		t.Errorf("nvme0n1: state %v tag %q", win.State(), win.Tag())
	}

	fs := byPath["/dev/vdb"]
	if fs.State() != HasData || fs.Tag() != "ext4" || len(fs.Partitions) != 0 {
		t.Errorf("vdb: state %v tag %q partitions %d", fs.State(), fs.Tag(), len(fs.Partitions))
	}

	// whole-disk LVM PV: the LV is no partition
	lvm := byPath["/dev/vdc"]
	if lvm.State() != HasData || len(lvm.Partitions) != 0 || lvm.Tag() != "LVM2_member" {
		t.Errorf("vdc: state %v tag %q partitions %d", lvm.State(), lvm.Tag(), len(lvm.Partitions))
	}
}

func TestMediumLabelsAreNoInstallation(t *testing.T) {
	for _, d := range load(t, "blank.json") {
		if d.Path == "/dev/sdb" && d.MCOS {
			t.Errorf("installer medium (MCOS-media_*) classified as installation")
		}
	}
}

func TestOldLsblkFormat(t *testing.T) {
	data := `{"blockdevices": [
		{"path": "/dev/sda", "type": "disk", "size": "17179869184", "ro": "0", "rm": "1", "model": null,
		 "children": [{"path": "/dev/sda1", "type": "part", "size": "1024", "partlabel": "MCOS-root"}]}
	]}`
	ds, err := Parse([]byte(data), "MCOS")
	if err != nil {
		t.Fatal(err)
	}
	d := ds[0]
	if d.Size != 16<<30 || d.ReadOnly || !d.Removable || !d.MCOS || d.MCOSVersion != "" || d.Tag() != "MCOS" {
		t.Errorf("got %+v", d)
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"0.10.0", "0.9.1", 1},
		{"0.9.1", "0.10.0", -1},
		{"1.0", "1.0.0", -1},
		{"1.0.0", "1.0.0", 0},
		{"1.0.0~rc1", "1.0.0~rc2", -1},
	} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestHumanSize(t *testing.T) {
	for _, c := range []struct {
		b    uint64
		want string
	}{
		{0, "0B"},
		{512, "512B"},
		{16 << 30, "16G"},
		{1000204886016, "931.5G"},
		{100 << 20, "100M"},
	} {
		if got := HumanSize(c.b); got != c.want {
			t.Errorf("HumanSize(%d) = %q, want %q", c.b, got, c.want)
		}
	}
}
