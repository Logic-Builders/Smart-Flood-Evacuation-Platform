package geo

import "math"

const earthRadiusKm = 6371.0

func toRadians(deg float64) float64 {
	return deg * math.Pi / 180
}

// Haversine returns the great-circle distance in km between two points.
func Haversine(lat1, lng1, lat2, lng2 float64) float64 {
	dLat := toRadians(lat2 - lat1)
	dLng := toRadians(lng2 - lng1)

	lat1 = toRadians(lat1)
	lat2 = toRadians(lat2)

	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	// Floating point can push a marginally outside [0,1]; clamp so the sqrt
	// arguments never go negative (which would return NaN).
	if a < 0 {
		a = 0
	} else if a > 1 {
		a = 1
	}

	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))

	return earthRadiusKm * c
}

// PointToSegmentKM returns the distance in km from point p to the straight
// segment a-b. It uses a local flat projection, which is accurate to well under
// a metre for the few-kilometre distances routing deals with.
func PointToSegmentKM(pLat, pLng, aLat, aLng, bLat, bLng float64) float64 {
	const degToRad = math.Pi / 180
	ky := degToRad * earthRadiusKm
	kx := ky * math.Cos(toRadians((aLat+bLat)/2))

	ax, ay := (aLng-pLng)*kx, (aLat-pLat)*ky
	bx, by := (bLng-pLng)*kx, (bLat-pLat)*ky
	dx, dy := bx-ax, by-ay

	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(ax, ay)
	}
	t := -(ax*dx + ay*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(ax+t*dx, ay+t*dy)
}
