package incident

import (
	"regexp"
	"slices"
	"strings"
)

// Frames nearest the crash site; deeper ones are mostly framework dispatch.
const maxFingerprintFrames = 5

var (
	callFrame   = regexp.MustCompile(`^\s*at\s+([^\s(]+)\(`) // Java, Kotlin, Scala, .NET
	nodeFrame   = regexp.MustCompile(`^\s*at\s+(?:(.+?)\s+\()?([^()\s]+?)(?::\d+){1,2}\)?\s*$`)
	pythonFrame = regexp.MustCompile(`^\s*File "([^"]+)", line \d+, in (\S+)`)
	rubyFrame   = regexp.MustCompile("^\\s*(?:from\\s+)?([^\\s:]+):\\d+:in\\s+[`']([^']+)'")
	phpFrame    = regexp.MustCompile(`^#\d+\s+([^(\s]+)\(\d+\):\s+([^(\s]+)`)
	goFunction  = regexp.MustCompile(`^([^\s(][^\s]*?)\((?:[0-9a-fx, .{}?]*|\.\.\.)\)$`)
	goLocation  = regexp.MustCompile(`^\s+(\S+\.go):\d+`)

	javaModule      = regexp.MustCompile(`^[\w.$-]*/+`)
	generatedLambda = regexp.MustCompile(`\$\$Lambda\$\d+/0x[0-9a-fA-F]+`)
	generatedIndex  = regexp.MustCompile(`\$\d+`)
	address         = regexp.MustCompile(`0x[0-9a-fA-F]+`)
	fileHash        = regexp.MustCompile(`[0-9a-fA-F]{8,}`)
)

// Runtime, standard library and dependency code.
var (
	libraryFunctions = []string{"java.", "javax.", "jdk.", "sun.", "kotlin.", "kotlinx.", "scala.", "System.", "Microsoft.", "runtime."}
	libraryPaths     = []string{"node_modules", "site-packages", "dist-packages", "/lib/python", "/usr/local/go/src/", "/pkg/mod/", "/gems/", "/vendor/"}
)

type stackFrame struct {
	file     string
	function string
}

// stackFrames returns normalized frames, crash site first, preferring
// application frames over library ones.
func stackFrames(stacktrace string) []string {
	frames := parseFrames(stacktrace)
	application := slices.DeleteFunc(slices.Clone(frames), stackFrame.library)
	if len(application) > 0 {
		frames = application
	}
	frames = frames[:min(len(frames), maxFingerprintFrames)]
	result := make([]string, 0, len(frames))
	for _, frame := range frames {
		result = append(result, frame.normalized())
	}
	return result
}

func parseFrames(stacktrace string) []stackFrame {
	lines := strings.Split(strings.ReplaceAll(stacktrace, "\r\n", "\n"), "\n")
	switch {
	case strings.Contains(stacktrace, "Traceback (most recent call last)"):
		return pythonFrames(lines)
	case strings.Contains(stacktrace, "goroutine ") && strings.Contains(stacktrace, ".go:"):
		return goFrames(lines)
	}
	var frames []stackFrame
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Caused by:") || strings.HasPrefix(trimmed, "---> ") || strings.HasPrefix(trimmed, "--- End of inner exception") {
			break
		}
		if match := callFrame.FindStringSubmatch(line); match != nil {
			frames = append(frames, stackFrame{function: javaModule.ReplaceAllString(generatedLambda.ReplaceAllString(match[1], "$$$$Lambda"), "")})
		} else if match := nodeFrame.FindStringSubmatch(line); match != nil {
			frames = append(frames, stackFrame{file: match[2], function: match[1]})
		} else if match := rubyFrame.FindStringSubmatch(line); match != nil {
			frames = append(frames, stackFrame{file: match[1], function: match[2]})
		} else if match := phpFrame.FindStringSubmatch(line); match != nil {
			frames = append(frames, stackFrame{file: match[1], function: match[2]})
		}
	}
	return frames
}

// Python prints the reported exception last, crash site at the bottom.
func pythonFrames(lines []string) []stackFrame {
	var frames []stackFrame
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "Traceback (most recent call last)") {
			frames = frames[:0]
		} else if match := pythonFrame.FindStringSubmatch(line); match != nil {
			frames = append(frames, stackFrame{file: match[1], function: match[2]})
		}
	}
	slices.Reverse(frames)
	return frames
}

// The first goroutine is the one that panicked.
func goFrames(lines []string) []stackFrame {
	var frames []stackFrame
	started := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "goroutine "):
			if started {
				return frames
			}
			started = true
		case strings.HasPrefix(trimmed, "created by "):
			return frames
		case goFunction.MatchString(trimmed):
			function := goFunction.FindStringSubmatch(trimmed)[1]
			if function != "panic" {
				frames = append(frames, stackFrame{function: function})
			}
		default:
			if match := goLocation.FindStringSubmatch(line); match != nil && len(frames) > 0 && frames[len(frames)-1].file == "" {
				frames[len(frames)-1].file = match[1]
			}
		}
	}
	return frames
}

func (frame stackFrame) library() bool {
	for _, prefix := range libraryFunctions {
		if strings.HasPrefix(frame.function, prefix) {
			return true
		}
	}
	if strings.HasPrefix(frame.file, "node:") || strings.HasPrefix(frame.file, "internal/") {
		return true
	}
	path := strings.ReplaceAll(frame.file, `\`, "/")
	for _, part := range libraryPaths {
		if strings.Contains(path, part) {
			return true
		}
	}
	return false
}

// normalized drops what differs between builds: directories, generated indexes, addresses, hashes.
func (frame stackFrame) normalized() string {
	function := strings.TrimPrefix(strings.TrimPrefix(frame.function, "async "), "new ")
	function = generatedIndex.ReplaceAllString(function, "$$")
	function = address.ReplaceAllString(function, "")
	file := frame.file
	if index := strings.LastIndexAny(file, `/\`); index >= 0 {
		file = file[index+1:]
	}
	file = fileHash.ReplaceAllString(file, "<hex>")
	switch {
	case file == "":
		return function
	case function == "":
		return file
	default:
		return file + ":" + function
	}
}
