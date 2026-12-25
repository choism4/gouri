package main

import (
	"fmt"
	"os"
	"time"

	"github.com/ebitengine/purego/objc"
)

// tryScale is an experiment: how does the scale of the display go back?
func tryScale() error {
	if err := mayDrive(os.Getenv); err != nil {
		return err
	}
	d, err := loadDisplays()
	if err != nil {
		return err
	}
	real := d.main()
	sel := objc.RegisterName
	watch := func(limit time.Duration) {
		last := ""
		for t := time.Now(); time.Since(t) < limit; time.Sleep(50 * time.Millisecond) {
			if now := fmt.Sprintf("main %d scale %v; real %d at %v", d.main(), d.scale(), real, d.bounds(real)); now != last {
				fmt.Printf("   %5d ms %s\n", time.Since(t).Milliseconds(), now)
				last = now
			}
		}
	}
	size := d.bounds(real)
	for round := range 3 {
		for _, way := range []string{"release", "origin back, then release", "release in a pool made around all"} {
			fmt.Printf("== %s, round %d\n", way, round)
			var pool objc.ID
			if way[len(way)-1] == 'l' {
				pool = objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
			}
			id, display, err := d.add(size)
			if err != nil {
				fmt.Println("   add:", err)
				continue
			}
			mode, err := d.double(id, size)
			fmt.Println("   mode:", mode != 0, err, "retained", objc.Send[uint64](display, sel("retainCount")))
			err = d.configure("main", func(c uintptr) int32 {
				return d.setMode(c, id, mode, 0) | d.origin(c, id, 0, 0) | d.origin(c, real, int32(size.W), 0)
			})
			fmt.Println("   configured:", err)
			watch(3 * time.Second)
			if way[0] == 'o' {
				err = d.configure("back", func(c uintptr) int32 {
					return d.origin(c, real, 0, 0) | d.origin(c, id, int32(size.W), 0)
				})
				fmt.Println("   origin back:", err)
				watch(2 * time.Second)
			}
			fmt.Println("   retained", objc.Send[uint64](display, sel("retainCount")))
			display.Send(sel("release"))
			if pool != 0 {
				pool.Send(sel("drain"))
			}
			watch(10 * time.Second)
		}
	}
	return nil
}
