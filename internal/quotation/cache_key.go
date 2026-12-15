package quotation

import "fmt"

// PartnerCacheKey builds the LGPD-safe tenant-isolated key documented in docs/sad.md:
// prumo:quote:v1:{tenant_id}:{partner}:{plate}:{document}:{birth_year}:{coverage}:{vehicle_year}:{value_cents}
func PartnerCacheKey(tenantID, partnerName string, request Request) string {
	req := request
	_ = req.Normalize()
	return fmt.Sprintf("prumo:quote:v1:%s:%s:%s:%s:%d:%s:%d:%d",
		tenantID,
		partnerName,
		req.Vehicle.Plate,
		req.Driver.Document,
		req.Driver.BirthYear,
		req.Coverage,
		req.Vehicle.Year,
		req.Vehicle.ValueCents,
	)
}