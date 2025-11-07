package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"time"
)

const Version = "1.1.0"

func main() {
	// Настройка логов
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	debug := flag.Bool("debug", false, "Keep merge tags in output")
	version := flag.Bool("version", false, "Show version")
	flag.Parse()

	if *version {
		fmt.Printf("yaml-merge version %s\n", Version)
		return
	}

	if len(flag.Args()) < 2 {
		fmt.Println("Usage: yaml-merge [--debug] source.yml merge.yml [output.yml]")
		fmt.Println("If output.yml is not specified, writes to stdout")
		os.Exit(1)
	}

	sourceFile := flag.Arg(0)
	mergeFile := flag.Arg(1)
	var outputFile string
	if len(flag.Args()) > 2 {
		outputFile = flag.Arg(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := run(ctx, sourceFile, mergeFile, outputFile, *debug); err != nil {
		log.Fatalf("❌ %v", err)
	}
}

func run(ctx context.Context, sourceFile, mergeFile, outputFile string, debug bool) error {
	sourceContent, err := os.ReadFile(sourceFile)
	if err != nil {
		return fmt.Errorf("error reading source file %q: %w", sourceFile, err)
	}

	mergeContent, err := os.ReadFile(mergeFile)
	if err != nil {
		return fmt.Errorf("error reading merge file %q: %w", mergeFile, err)
	}

	result, err := mergeYAML(ctx, string(sourceContent), string(mergeContent), debug)
	if err != nil {
		return fmt.Errorf("error merging YAML: %w", err)
	}

	if outputFile != "" {
		if err := os.WriteFile(outputFile, []byte(result), 0o644); err != nil {
			return fmt.Errorf("error writing output file %q: %w", outputFile, err)
		}
		fmt.Printf("✅ Successfully merged files. Output written to: %s\n", outputFile)
	} else {
		fmt.Print(result)
	}
	return nil
}

func mergeYAML(ctx context.Context, source, merge string, debug bool) (string, error) {
	mergeMarkerRegex := regexp.MustCompile(`(?m)^([ \t]*)(?:-\s*)?#merge(\d+)`)

	result := source
	mergeMarkers := mergeMarkerRegex.FindAllStringSubmatch(source, -1)

	if len(mergeMarkers) == 0 {
		return "", errors.New("no merge markers found in source file")
	}

	for _, marker := range mergeMarkers {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}

		indent := marker[1] // отступ перед {mergeN}
		mergeID := marker[2]

		pattern := fmt.Sprintf(`(?s)#m%[1]sstart(.*?)#m%[1]send`, mergeID)
		blockRegexWithID := regexp.MustCompile(pattern)
		blocks := blockRegexWithID.FindAllStringSubmatch(merge, -1)
		if len(blocks) == 0 {
			return "", fmt.Errorf("no block found for merge%s", mergeID)
		}

		blockContent := strings.Trim(blocks[0][1], "\n\r ")

		lines := strings.Split(blockContent, "\n")

		// вычисляем минимальный общий отступ
		minIndent := -1
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			leadingSpaces := len(line) - len(strings.TrimLeft(line, " "))
			if minIndent == -1 || leadingSpaces < minIndent {
				minIndent = leadingSpaces
			}
		}

		// убираем общий отступ
		for i := range lines {
			if len(lines[i]) >= minIndent {
				lines[i] = lines[i][minIndent:]
			}
		}

		// добавляем отступ из source.yml
		var builder strings.Builder
		for i, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			builder.WriteString(indent)
			builder.WriteString(line)
			if i < len(lines)-1 {
				builder.WriteString("\n")
			}
		}

		var replacement string
		if debug {
			replacement = fmt.Sprintf("{m%sstart}\n%s\n%s{m%send}", mergeID, builder.String(), indent, mergeID)
		} else {
			replacement = builder.String()
		}

		result = strings.ReplaceAll(result, marker[0], replacement)
	}

	if !debug {
		allTagsRegex := regexp.MustCompile(`(?m)^\s*\{m\d+(?:start|end)\}\s*$`)
		result = allTagsRegex.ReplaceAllString(result, "")
	}

	// убираем лишние пустые строки
	result = strings.ReplaceAll(result, "\r", "")
	result = regexp.MustCompile(`\n{3,}`).ReplaceAllString(result, "\n\n")

	return strings.TrimSpace(result) + "\n", nil
}
