package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"unicode/utf16"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Println("Usage:")
		fmt.Println("  conquer-tile-renderer <root-directory> <tiles.json> <output.png>")
		os.Exit(1)
	}

	rootDir := os.Args[1]
	jsonPath := os.Args[2]
	outputPath := os.Args[3]

	grid, err := readGrid(jsonPath)
	if err != nil {
		exitErr(err)
	}

	if len(grid) == 0 || len(grid[0]) == 0 {
		exitErr(fmt.Errorf("JSON grid is empty"))
	}

	rows := len(grid)
	cols := len(grid[0])
	totalTiles := rows * cols

	fmt.Printf("Loaded grid: %d rows x %d columns = %d tiles\n", rows, cols, totalTiles)

	tempDir, err := os.MkdirTemp("", "dds-map-stitcher-*")
	if err != nil {
		exitErr(err)
	}
	defer os.RemoveAll(tempDir)

	pngGrid := make([][]string, rows)

	var tileWidth, tileHeight int
	converted := 0

	fmt.Println("Converting DDS tiles to PNG...")

	for y, row := range grid {
		if len(row) != cols {
			exitErr(fmt.Errorf("row %d has %d columns, expected %d", y, len(row), cols))
		}

		pngGrid[y] = make([]string, len(row))

		for x, relativeDDSPath := range row {
			if relativeDDSPath == "" {
				exitErr(fmt.Errorf("empty DDS path at row %d, col %d", y, x))
			}

			converted++

			fullDDSPath := filepath.Join(rootDir, relativeDDSPath)

			fmt.Printf(
				"[%d/%d] Converting row %d, col %d: %s\n",
				converted,
				totalTiles,
				y,
				x,
				relativeDDSPath,
			)

			outPng := filepath.Join(tempDir, fmt.Sprintf("tile_%04d_%04d.png", y, x))

			err := convertDDSToPNG(fullDDSPath, outPng)
			if err != nil {
				exitErr(fmt.Errorf("failed converting %s: %w", fullDDSPath, err))
			}

			img, err := openPNG(outPng)
			if err != nil {
				exitErr(fmt.Errorf("failed reading converted PNG %s: %w", outPng, err))
			}

			b := img.Bounds()
			w := b.Dx()
			h := b.Dy()

			if tileWidth == 0 && tileHeight == 0 {
				tileWidth = w
				tileHeight = h
				fmt.Printf("Detected tile size: %dx%d\n", tileWidth, tileHeight)
			} else if w != tileWidth || h != tileHeight {
				exitErr(fmt.Errorf(
					"tile size mismatch at row %d, col %d: got %dx%d, expected %dx%d",
					y,
					x,
					w,
					h,
					tileWidth,
					tileHeight,
				))
			}

			pngGrid[y][x] = outPng
		}
	}

	fmt.Println("DDS conversion complete.")
	fmt.Println("Stitching final image...")

	err = stitchPNGs(pngGrid, tileWidth, tileHeight, outputPath)
	if err != nil {
		exitErr(err)
	}

	fmt.Println("Done.")
	fmt.Println(outputPath)
}

func readGrid(path string) ([][]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// UTF-8 BOM
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}

	// UTF-16 LE BOM
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		u16 := make([]uint16, 0, (len(data)-2)/2)

		for i := 2; i+1 < len(data); i += 2 {
			u16 = append(u16, uint16(data[i])|uint16(data[i+1])<<8)
		}

		data = []byte(string(utf16.Decode(u16)))
	}

	// UTF-16 BE BOM
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		u16 := make([]uint16, 0, (len(data)-2)/2)

		for i := 2; i+1 < len(data); i += 2 {
			u16 = append(u16, uint16(data[i+1])|uint16(data[i])<<8)
		}

		data = []byte(string(utf16.Decode(u16)))
	}

	var grid [][]string

	err = json.Unmarshal(data, &grid)
	if err != nil {
		return nil, err
	}

	return grid, nil
}

func convertDDSToPNG(inputPath, outputPath string) error {
	cmd := exec.Command("magick", inputPath, outputPath)

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v\n%s", err, string(output))
	}

	return nil
}

func openPNG(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	img, err := png.Decode(file)
	if err != nil {
		return nil, err
	}

	return img, nil
}

func stitchPNGs(grid [][]string, tileWidth int, tileHeight int, outputPath string) error {
	rows := len(grid)
	cols := len(grid[0])
	totalTiles := rows * cols

	finalWidth := cols * tileWidth
	finalHeight := rows * tileHeight

	fmt.Printf("Final image size: %dx%d\n", finalWidth, finalHeight)

	canvas := image.NewNRGBA(image.Rect(0, 0, finalWidth, finalHeight))

	stitched := 0

	for y, row := range grid {
		for x, pngPath := range row {
			stitched++

			fmt.Printf(
				"[%d/%d] Stitching row %d, col %d\n",
				stitched,
				totalTiles,
				y,
				x,
			)

			img, err := openPNG(pngPath)
			if err != nil {
				return err
			}

			dstRect := image.Rect(
				x*tileWidth,
				y*tileHeight,
				(x+1)*tileWidth,
				(y+1)*tileHeight,
			)

			draw.Draw(canvas, dstRect, img, img.Bounds().Min, draw.Over)
		}
	}

	outputDir := filepath.Dir(outputPath)

	if outputDir != "." {
		err := os.MkdirAll(outputDir, 0755)
		if err != nil {
			return err
		}
	}

	fmt.Println("Writing PNG file...")

	outFile, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer outFile.Close()

	return png.Encode(outFile, canvas)
}

func exitErr(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}