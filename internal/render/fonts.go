package render

import (
	_ "embed"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

// Fonts are embedded (SIL OFL 1.1, licences in fonts/). No system fonts are read.
var (
	//go:embed fonts/Inter-Light.ttf
	interLight []byte
	//go:embed fonts/Inter-Regular.ttf
	interRegular []byte
	//go:embed fonts/Inter-SemiBold.ttf
	interSemiBold []byte
	//go:embed fonts/Inter-ExtraBold.ttf
	interExtraBold []byte
	//go:embed fonts/JetBrainsMono-Regular.ttf
	monoRegular []byte
	//go:embed fonts/JetBrainsMono-Bold.ttf
	monoBold []byte
)

type family int

const (
	Light family = iota
	Regular
	SemiBold
	ExtraBold
	Mono
	MonoBold
)

var (
	fontOnce sync.Once
	parsed   [6]*opentype.Font
	faceMu   sync.Mutex
	faces    = map[[2]int]font.Face{}
)

func face(f family, px float64) font.Face {
	fontOnce.Do(func() {
		for i, b := range [][]byte{interLight, interRegular, interSemiBold, interExtraBold, monoRegular, monoBold} {
			ft, err := opentype.Parse(b)
			if err != nil {
				panic(err) // embedded asset: a parse failure is a build defect
			}
			parsed[i] = ft
		}
	})
	key := [2]int{int(f), int(px * 10)}
	faceMu.Lock()
	defer faceMu.Unlock()
	if fc, ok := faces[key]; ok {
		return fc
	}
	fc, err := opentype.NewFace(parsed[f], &opentype.FaceOptions{Size: px, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	faces[key] = fc
	return fc
}
