package main

import (
	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"image"
	"os"
	"vaultlatch/internal/skin"
)

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func main() {
	var imgs []image.Image
	for _, n := range []int{16, 20, 24, 32, 40, 48, 64, 80, 96, 128, 256} {
		imgs = append(imgs, skin.Icon(n))
	}
	ico, e := winres.NewIconFromImages(imgs)
	check(e)
	var rs winres.ResourceSet
	check(rs.SetIcon(winres.ID(1), ico))
	rs.SetManifest(winres.AppManifest{Description: "VaultLatch 0.8.1", UseCommonControlsV6: true, ExecutionLevel: winres.AsInvoker, DPIAwareness: winres.DPIAware})
	v := [4]uint16{0, 8, 1, 0}
	info := version.Info{FileVersion: v, ProductVersion: v}
	check(info.Set(0, version.ProductName, "VaultLatch"))
	check(info.Set(0, version.FileDescription, "VaultLatch for Obsidian"))
	check(info.Set(0, version.OriginalFilename, "VaultLatch.exe"))
	check(info.Set(0, version.FileVersion, "0.8.1.0"))
	check(info.Set(0, version.ProductVersion, "0.8.1"))
	rs.SetVersionInfo(info)
	out, e := os.Create("resources_windows_amd64.syso")
	check(e)
	check(rs.WriteObject(out, winres.ArchAMD64))
	check(out.Close())
}
