package project

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// cronRanges are the numbers each field of a cron expression can hold: minute,
// hour, day of month, month and day of week (component v2 §5.7).
var cronRanges = [...]struct{ least, most int }{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}

var (
	cronSpaces  = regexp.MustCompile(`[ \t]+`)
	cronElement = regexp.MustCompile(`^(?:\*|(\d+)(?:-(\d+))?)(?:/(\d+))?$`)
)

// schedule is a cron expression, as the numbers each field matches.
type schedule struct {
	minutes, hours, dates, months, weekdays []int
	// eitherDay says that both day fields are restricted, so that a day matching
	// one of them is due (COMP-JOB-002).
	eitherDay bool
}

// readCron reads a cron expression, or reports false for one with a field outside
// the grammar or its range. The schema has checked that there are five.
func readCron(expression string) (*schedule, bool) {
	fields := cronSpaces.Split(expression, -1)
	if len(fields) != len(cronRanges) {
		return nil, false
	}

	var matched [len(cronRanges)][]int

	for i, field := range fields {
		for element := range strings.SplitSeq(field, ",") {
			numbers, valid := cronNumbers(element, cronRanges[i].least, cronRanges[i].most)
			if !valid {
				return nil, false
			}

			matched[i] = append(matched[i], numbers...)
		}

		slices.Sort(matched[i])
		matched[i] = slices.Compact(matched[i])
	}

	return &schedule{
		minutes: matched[0], hours: matched[1], dates: matched[2], months: matched[3], weekdays: matched[4],
		eitherDay: fields[2] != "*" && fields[4] != "*",
	}, true
}

// cronNumbers is what one element of a field matches: *, n or n-m, each with an
// optional step. A step after one number runs to the end of the range.
func cronNumbers(element string, least, most int) ([]int, bool) {
	parts := cronElement.FindStringSubmatch(element)
	if parts == nil {
		return nil, false
	}

	from, upTo, step := least, most, 1

	for _, part := range []struct {
		text string
		into *int
	}{{parts[1], &from}, {parts[2], &upTo}, {parts[3], &step}} {
		if part.text == "" {
			continue
		}

		number, err := strconv.Atoi(part.text)
		if err != nil {
			// Only a step can be this large and still be right: it goes past the end.
			number = most + 1
		}

		*part.into = number
	}

	if parts[1] != "" && parts[2] == "" && parts[3] == "" {
		upTo = from
	}

	if from < least || upTo > most || from > upTo || step == 0 {
		return nil, false
	}

	var numbers []int
	for number := from; number <= upTo; number += step {
		numbers = append(numbers, number)
	}

	return numbers, true
}

// period is the shortest time between two runs in a row, or 0 for a schedule that
// never falls due.
//
// The calendar repeats every 400 years, and every day a schedule falls due on has
// the same times. The shortest time is then within a day, or from the last time
// of a due day to the first of the next.
func (s *schedule) period() time.Duration {
	// 146097 days, which is 20871 weeks.
	const cycleDays, minutesInHour, day = 146097, 60, 24 * time.Hour

	firstDue, lastDue, fewest := -1, -1, cycleDays
	date := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)

	for number := range cycleDays {
		if s.due(date.AddDate(0, 0, number)) {
			if firstDue < 0 {
				firstDue = number
			} else {
				fewest = min(fewest, number-lastDue)
			}

			lastDue = number
		}
	}

	if firstDue < 0 {
		return 0
	}

	fewest = min(fewest, firstDue+cycleDays-lastDue)

	var times []time.Duration

	for _, hour := range s.hours {
		for _, minute := range s.minutes {
			times = append(times, time.Duration(hour*minutesInHour+minute)*time.Minute)
		}
	}

	shortest := time.Duration(fewest)*day - (times[len(times)-1] - times[0])

	for i := 1; i < len(times); i++ {
		shortest = min(shortest, times[i]-times[i-1])
	}

	return shortest
}

func (s *schedule) due(day time.Time) bool {
	if !slices.Contains(s.months, int(day.Month())) {
		return false
	}

	date, weekday := slices.Contains(s.dates, day.Day()), slices.Contains(s.weekdays, int(day.Weekday()))
	if s.eitherDay {
		return date || weekday
	}

	return date && weekday
}
