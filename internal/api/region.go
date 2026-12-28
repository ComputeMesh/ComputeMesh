package api

import "strings"

// Countries of the cloud regions. A region not listed leaves the country to
// the owner.
var regionCountry = map[string]string{}

func init() {
	for country, regions := range map[string]string{
		"AE": "aws:me-central-1 azure:uaenorth gcp:me-central2",
		"AU": "aws:ap-southeast-2 aws:ap-southeast-4 azure:australiaeast azure:australiasoutheast gcp:australia-southeast1 gcp:australia-southeast2",
		"BE": "gcp:europe-west1",
		"BR": "aws:sa-east-1 azure:brazilsouth gcp:southamerica-east1",
		"CA": "aws:ca-central-1 aws:ca-west-1 azure:canadacentral azure:canadaeast gcp:northamerica-northeast1 gcp:northamerica-northeast2",
		"CH": "aws:eu-central-2 azure:switzerlandnorth gcp:europe-west6",
		"CN": "aws:cn-north-1 aws:cn-northwest-1 azure:chinanorth azure:chinanorth3 azure:chinaeast azure:chinaeast2",
		"DE": "aws:eu-central-1 azure:germanywestcentral gcp:europe-west3 gcp:europe-west10",
		"ES": "aws:eu-south-2 azure:spaincentral gcp:europe-southwest1",
		"FI": "gcp:europe-north1",
		"FR": "aws:eu-west-3 azure:francecentral gcp:europe-west9",
		"GB": "aws:eu-west-2 azure:uksouth azure:ukwest gcp:europe-west2",
		"IE": "aws:eu-west-1 azure:northeurope",
		"IL": "aws:il-central-1 azure:israelcentral gcp:me-west1",
		"IN": "aws:ap-south-1 aws:ap-south-2 azure:centralindia azure:southindia gcp:asia-south1 gcp:asia-south2",
		"IT": "aws:eu-south-1 azure:italynorth gcp:europe-west8 gcp:europe-west12",
		"JP": "aws:ap-northeast-1 aws:ap-northeast-3 azure:japaneast azure:japanwest gcp:asia-northeast1 gcp:asia-northeast2",
		"KR": "aws:ap-northeast-2 azure:koreacentral gcp:asia-northeast3",
		"NL": "azure:westeurope gcp:europe-west4",
		"NO": "azure:norwayeast",
		"PL": "azure:polandcentral gcp:europe-central2",
		"SE": "aws:eu-north-1 azure:swedencentral",
		"SG": "aws:ap-southeast-1 azure:southeastasia gcp:asia-southeast1",
		"US": "aws:us-east-1 aws:us-east-2 aws:us-west-1 aws:us-west-2 azure:eastus azure:eastus2 azure:centralus azure:westus azure:westus2 azure:westus3 azure:southcentralus azure:northcentralus gcp:us-central1 gcp:us-east1 gcp:us-east4 gcp:us-east5 gcp:us-south1 gcp:us-west1 gcp:us-west2 gcp:us-west3 gcp:us-west4",
		"ZA": "aws:af-south-1 azure:southafricanorth gcp:africa-south1",
	} {
		for _, r := range strings.Fields(regions) {
			regionCountry[r] = country
		}
	}
}
