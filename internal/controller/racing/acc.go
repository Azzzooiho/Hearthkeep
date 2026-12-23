// SPDX-License-Identifier: AGPL-3.0-or-later

package racing

import "strconv"

// ACC cannot be asked what it has, so its cars and tracks are listed here.
// A new car or track needs a new line.

type accCar struct {
	id          int
	name, group string
}

// Car model numbers and names: accweb v1.27.0 (public/src/data/cars.js),
// January 2026. The groups follow the server handbook's.
var accCars = []accCar{
	{0, "Porsche 991 GT3 R", "GT3"},
	{1, "Mercedes-AMG GT3", "GT3"},
	{2, "Ferrari 488 GT3", "GT3"},
	{3, "Audi R8 LMS", "GT3"},
	{4, "Lamborghini Huracán GT3", "GT3"},
	{5, "McLaren 650S GT3", "GT3"},
	{6, "Nissan GT-R Nismo GT3 2018", "GT3"},
	{7, "BMW M6 GT3", "GT3"},
	{8, "Bentley Continental GT3 2018", "GT3"},
	{9, "Porsche 991II GT3 Cup", "GTC"},
	{10, "Nissan GT-R Nismo GT3 2017", "GT3"},
	{11, "Bentley Continental GT3 2016", "GT3"},
	{12, "Aston Martin V12 Vantage GT3", "GT3"},
	{13, "Lamborghini Gallardo R-EX", "GT3"},
	{14, "Emil Frey Jaguar G3", "GT3"},
	{15, "Lexus RC F GT3", "GT3"},
	{16, "Lamborghini Huracán Evo (2019)", "GT3"},
	{17, "Honda NSX GT3", "GT3"},
	{18, "Lamborghini Huracán SuperTrofeo", "GTC"},
	{19, "Audi R8 LMS Evo (2019)", "GT3"},
	{20, "Aston Martin V8 Vantage GT3 (2019)", "GT3"},
	{21, "Honda NSX Evo (2019)", "GT3"},
	{22, "McLaren 720S GT3 (2019)", "GT3"},
	{23, "Porsche 911II GT3 R (2019)", "GT3"},
	{24, "Ferrari 488 GT3 Evo 2020", "GT3"},
	{25, "Mercedes-AMG GT3 2020", "GT3"},
	{26, "Ferrari 488 Challenge Evo", "GTC"},
	{27, "BMW M2 CS Racing", "TCX"},
	{28, "Porsche 911 GT3 Cup (Type 992)", "GTC"},
	{29, "Lamborghini Huracán Super Trofeo EVO2", "GTC"},
	{30, "BMW M4 GT3", "GT3"},
	{31, "Audi R8 LMS GT3 evo II", "GT3"},
	{32, "Ferrari 296 GT3", "GT3"},
	{33, "Lamborghini Huracán Evo2", "GT3"},
	{34, "Porsche 992 GT3 R", "GT3"},
	{35, "McLaren 720S GT3 Evo (2023)", "GT3"},
	{36, "Ford Mustang GT3", "GT3"},
	{50, "Alpine A110 GT4", "GT4"},
	{51, "Aston Martin V8 Vantage GT4", "GT4"},
	{52, "Audi R8 LMS GT4", "GT4"},
	{53, "BMW M4 GT4", "GT4"},
	{55, "Chevrolet Camaro GT4", "GT4"},
	{56, "Ginetta G55 GT4", "GT4"},
	{57, "KTM X-Bow GT4", "GT4"},
	{58, "Maserati MC GT4", "GT4"},
	{59, "McLaren 570S GT4", "GT4"},
	{60, "Mercedes-AMG GT4", "GT4"},
	{61, "Porsche 718 Cayman GT4", "GT4"},
	{80, "Audi R8 LMS GT2", "GT2"},
	{82, "KTM XBOW GT2", "GT2"},
	{83, "Maserati MC20 GT2", "GT2"},
	{84, "Mercedes AMG GT2", "GT2"},
	{85, "Porsche 911 GT2 RS CS Evo", "GT2"},
	{86, "Porsche 935", "GT2"},
}

type accTrack struct {
	id, name string
	// pits is the number of pit boxes, which limits the cars: on public
	// servers, and on private ones.
	public, private int
}

// Tracks: accweb v1.27.0 (tracks.js). Pit boxes: accd (accd/state.c), whose
// author took them from the official server.
var accTracks = []accTrack{
	{"barcelona", "Barcelona", 29, 50},
	{"brands_hatch", "Brands Hatch", 32, 50},
	{"cota", "Circuit of the Americas", 30, 70},
	{"donington", "Donington Park", 37, 50},
	{"hungaroring", "Hungaroring", 27, 50},
	{"imola", "Imola", 30, 50},
	{"indianapolis", "Indianapolis", 30, 60},
	{"kyalami", "Kyalami", 40, 50},
	{"laguna_seca", "Laguna Seca", 30, 50},
	{"misano", "Misano", 30, 50},
	{"monza", "Monza", 29, 60},
	{"mount_panorama", "Mount Panorama (Bathurst)", 36, 50},
	{"nurburgring", "Nürburgring GP", 30, 50},
	{"nurburgring_24h", "Nürburgring 24h", 50, 110},
	{"oulton_park", "Oulton Park", 28, 50},
	{"paul_ricard", "Paul Ricard", 33, 80},
	{"red_bull_ring", "Red Bull Ring", 28, 50},
	{"silverstone", "Silverstone", 36, 60},
	{"snetterton", "Snetterton", 26, 50},
	{"spa", "Spa-Francorchamps", 82, 82},
	{"suzuka", "Suzuka", 51, 105},
	{"valencia", "Valencia", 29, 60},
	{"watkins_glen", "Watkins Glen", 30, 60},
	{"zandvoort", "Zandvoort", 25, 50},
	{"zolder", "Zolder", 34, 50},
}

// ACCContent is what an ACC server has.
func ACCContent(public bool) (tracks []TrackFact, cars []CarFact) {
	for _, t := range accTracks {
		pits := t.private
		if public {
			pits = min(t.public, 30)
		}
		tracks = append(tracks, TrackFact{ID: t.id, Name: t.name, Layouts: []LayoutFact{{Pits: pits}}})
	}
	for _, c := range accCars {
		cars = append(cars, CarFact{ID: strconv.Itoa(c.id), Name: c.name, Group: c.group})
	}
	return tracks, cars
}

// ACCNames are the names of a track and a car model, or the raw values.
func ACCNames(track, model string) (trackName, modelName string) {
	trackName, modelName = track, model
	for _, t := range accTracks {
		if t.id == track {
			trackName = t.name
		}
	}
	for _, c := range accCars {
		if strconv.Itoa(c.id) == model {
			modelName = c.name
		}
	}
	return trackName, modelName
}
