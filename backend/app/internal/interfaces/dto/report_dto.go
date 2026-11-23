package dto

// Frontend sends SubmitReportRequest
type SubmitReportRequest struct {
	Latitude    *float64 `json:"latitude" binding:"required"`
	Longitude   *float64 `json:"longitude" binding:"required"`
	ReportType  string   `json:"report_type" binding:"required"`
	Severity    int      `json:"severity" binding:"required"`
	Description string   `json:"description"`
}

// RouteRequest uses pointers so a coordinate of exactly 0 is accepted while a
// missing field is still detected.
type RouteRequest struct {
	StartLat *float64 `json:"start_lat"`
	StartLng *float64 `json:"start_lng"`
	EndLat   *float64 `json:"end_lat"`
	EndLng   *float64 `json:"end_lng"`
}

// Backend sends ReportResponse back
type ReportResponse struct {
	ID          string      `json:"id"`
	ReportType  string      `json:"report_type"`
	Severity    int         `json:"severity"`
	Description string      `json:"description"`
	Status      string      `json:"status"`
	Location    LocationDTO `json:"location"`
	SubmittedAt string      `json:"submitted_at"`
	ExpiresAt   string      `json:"expires_at"`
}

// LocationDTO matches the nested {latitude, longitude} shape both the dashboard
// (Reports.jsx) and the mobile app (HazardReport type) already expect.
type LocationDTO struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}
