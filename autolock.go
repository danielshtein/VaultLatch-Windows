package main

type interval struct {
	minutes uint32
	label   string
}

var intervals = [...]interval{
	{10, "10 минут"}, {15, "15 минут"}, {30, "30 минут"},
	{60, "1 час"}, {300, "5 часов"}, {720, "12 часов"},
}

func timeoutFor(minutes uint64) interval {
	for _, it := range intervals {
		if uint64(it.minutes) == minutes {
			return it
		}
	}
	return intervals[1]
}

// LASTINPUTINFO.dwTime has 32 bits. Subtraction is modulo 2^32 even
// when the system has crossed a 49.7-day tick boundary since the input.
func idleExpired(now, last, minutes uint32) bool {
	return now-last >= minutes*60000
}

const (
	suspend         = 4
	resumeUser      = 7
	resumeAutomatic = 18
)

func lockOnPower(event uintptr) bool {
	return event == suspend || event == resumeUser || event == resumeAutomatic
}
