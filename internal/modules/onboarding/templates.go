package onboarding

import (
	"fmt"

	"github.com/aiforge/aiforge/assets"
)

// Template is one onboarding sample: a business Solution, a Capability with a
// full contract and a preset acceptance gate, a Dataset (a committed CSV), and
// a Feature Set that materializes into a model-ready version. The three
// templates deliberately span two capability types (classification ×2,
// regression ×1) to show the breadth of the platform (P-018 D5).
//
// Depth is "ready to train, not yet trained" (D6): training is left as the
// first hands-on moment of the guided tour, so no model or deployment is seeded.
type Template struct {
	// Key is the stable identifier the picker sends to choose this template
	// (POST /me/onboarding/template). It never changes once shipped.
	Key string

	SolutionName        string
	SolutionDescription string
	BusinessDomain      string

	CapabilityName        string
	CapabilityDescription string
	CapabilityType        string
	InputSchema           map[string]any
	OutputSchema          map[string]any
	AcceptanceCriteria    []AcceptanceRule

	DatasetName        string
	DatasetDescription string
	CSVFile            string // basename under assets/sample-data/

	FeatureSetName        string
	FeatureSetDescription string
	Features              []FeatureSpec
	TargetColumn          string
	ProblemType           string
}

// CSV returns the embedded sample CSV bytes for this template.
func (t Template) CSV() ([]byte, error) {
	b, err := assets.SampleData.ReadFile("sample-data/" + t.CSVFile)
	if err != nil {
		return nil, fmt.Errorf("read embedded sample %q: %w", t.CSVFile, err)
	}
	return b, nil
}

// field builds one contract field entry.
func field(name, typ string, required bool) map[string]any {
	return map[string]any{"name": name, "type": typ, "required": required}
}

// schema wraps a field list under the given array key ("inputs"/"outputs").
func schema(key string, fields ...map[string]any) map[string]any {
	arr := make([]any, len(fields))
	for i, f := range fields {
		arr[i] = f
	}
	return map[string]any{key: arr}
}

// num is a mapped numerical feature.
func num(column string) FeatureSpec { return FeatureSpec{Column: column, Role: "numerical"} }

// numNullable is a mapped numerical feature that tolerates missing values,
// filling them with fill (used for columns with sparse gaps, e.g. avg order
// value in the churn sample).
func numNullable(column, fill string) FeatureSpec {
	return FeatureSpec{Column: column, Role: "numerical", Nullable: true, FillValue: fill}
}

// cat is a mapped categorical feature (label-encoded).
func cat(column string) FeatureSpec {
	return FeatureSpec{Column: column, Role: "categorical", Encoding: "label"}
}

// daysSince is a derived numerical feature computing days between the frozen
// reference_time and a date column (P-088). It doubles as the tour's lesson in
// derived features; its source column must be declared required in the contract
// so the P-089 deploy-time cross-check passes.
func daysSince(name, column string) FeatureSpec {
	return FeatureSpec{Name: name, Role: "numerical", Transform: "days_since(reference_time, " + column + ")"}
}

// Template keys — the stable identifiers the picker sends. Never rename.
const (
	KeyCustomerIntelligence = "customer_intelligence"
	KeyAssetIntelligence    = "asset_intelligence"
	KeyRetailIntelligence   = "retail_intelligence"
)

// Templates returns the three onboarding sample definitions. It is a pure
// function (no I/O beyond the embedded CSV read in Template.CSV) so tests can
// assert the contracts and feature specs directly.
func Templates() []Template {
	return []Template{
		customerIntelligence(),
		assetIntelligence(),
		retailIntelligence(),
	}
}

// TemplateByKey returns the template with the given stable key, and false when
// the key is unknown (the caller maps that to a 422).
func TemplateByKey(key string) (Template, bool) {
	for _, t := range Templates() {
		if t.Key == key {
			return t, true
		}
	}
	return Template{}, false
}

// customerIntelligence — reduce subscription churn (classification).
func customerIntelligence() Template {
	return Template{
		Key:          KeyCustomerIntelligence,
		SolutionName: "Customer Intelligence",
		SolutionDescription: "Understand which subscription customers are at risk of leaving, " +
			"so the team can reach out before they churn. Groups the churn-prediction " +
			"capability that scores each customer's likelihood to cancel.",
		BusinessDomain: "Customer Retention",

		CapabilityName: "Churn Prediction",
		CapabilityDescription: "Estimates whether a customer will cancel their subscription, " +
			"from their tenure, spend, and recent engagement.",
		CapabilityType: "classification",
		InputSchema: schema("inputs",
			field("tenure_months", "integer", true),
			field("monthly_charges", "number", true),
			field("total_charges", "number", true),
			field("total_transactions", "integer", true),
			field("average_order_value", "number", false),
			field("last_login_date", "date", true),
			field("signup_timestamp", "datetime", true),
		),
		OutputSchema:       schema("outputs", field("churn_label", "integer", true)),
		AcceptanceCriteria: []AcceptanceRule{{Metric: "accuracy", Operator: ">=", Threshold: 0.72}},

		DatasetName: "Customer Churn",
		DatasetDescription: "Anonymized subscription customers with tenure, billing, engagement, " +
			"and a churn label. Sample data for the getting-started tour.",
		CSVFile: "customer_churn.csv",

		FeatureSetName:        "Churn Features v1",
		FeatureSetDescription: "Billing and engagement features plus recency derived from last login and signup.",
		Features: []FeatureSpec{
			num("tenure_months"),
			num("monthly_charges"),
			num("total_charges"),
			num("total_transactions"),
			numNullable("average_order_value", "0"),
			daysSince("days_since_last_login", "last_login_date"),
			daysSince("days_since_signup", "signup_timestamp"),
		},
		TargetColumn: "churn_label",
		ProblemType:  "classification",
	}
}

// assetIntelligence — prevent machine downtime (classification).
func assetIntelligence() Template {
	return Template{
		Key:          KeyAssetIntelligence,
		SolutionName: "Asset Intelligence",
		SolutionDescription: "Catch equipment failures before they cause unplanned downtime. " +
			"Groups the failure-prediction capability that flags machines likely to " +
			"fail within the next 30 days.",
		BusinessDomain: "Predictive Maintenance",

		CapabilityName: "Failure Prediction 30d",
		CapabilityDescription: "Predicts whether a machine will fail within 30 days, from its " +
			"operating conditions and time since last maintenance.",
		CapabilityType: "classification",
		InputSchema: schema("inputs",
			field("machine_type", "category", true),
			field("operating_hours", "integer", true),
			field("temperature_c", "number", true),
			field("vibration_mm_s", "number", true),
			field("pressure_bar", "number", true),
			field("load_percent", "number", true),
			field("last_maintenance_date", "date", true),
		),
		OutputSchema:       schema("outputs", field("failure_within_30d", "integer", true)),
		AcceptanceCriteria: []AcceptanceRule{{Metric: "accuracy", Operator: ">=", Threshold: 0.75}},

		DatasetName: "Machine Sensor Readings",
		DatasetDescription: "Per-machine operating snapshots (temperature, vibration, pressure, load) " +
			"with a 30-day failure label. Sample data for the getting-started tour.",
		CSVFile: "machine_sensor_readings.csv",

		FeatureSetName:        "Failure Features v1",
		FeatureSetDescription: "Operating-condition features, machine type, and time since last maintenance.",
		Features: []FeatureSpec{
			cat("machine_type"),
			num("operating_hours"),
			num("temperature_c"),
			num("vibration_mm_s"),
			num("pressure_bar"),
			num("load_percent"),
			daysSince("days_since_maintenance", "last_maintenance_date"),
		},
		TargetColumn: "failure_within_30d",
		ProblemType:  "classification",
	}
}

// retailIntelligence — plan weekly stock (regression).
func retailIntelligence() Template {
	return Template{
		Key:          KeyRetailIntelligence,
		SolutionName: "Retail Intelligence",
		SolutionDescription: "Plan weekly stock with confidence by estimating how many units each " +
			"product will sell. Groups the demand-estimate capability that forecasts " +
			"weekly units sold per store and category.",
		BusinessDomain: "Demand Planning",

		CapabilityName: "Weekly Demand Estimate",
		CapabilityDescription: "Estimates units sold for a store/product in a given week, from price, " +
			"promotion, season, and weather.",
		CapabilityType: "regression",
		InputSchema: schema("inputs",
			field("product_category", "category", true),
			field("base_price", "number", true),
			field("discount_percent", "number", true),
			field("promo_flag", "integer", true),
			field("holiday_flag", "integer", true),
			field("avg_temperature_c", "number", true),
			field("week_start_date", "date", true),
		),
		OutputSchema:       schema("outputs", field("units_sold", "number", true)),
		AcceptanceCriteria: []AcceptanceRule{{Metric: "r2", Operator: ">=", Threshold: 0.85}},

		DatasetName: "Weekly Retail Demand",
		DatasetDescription: "Weekly store/category sales with price, discount, promotion, holiday, and " +
			"weather. Sample data for the getting-started tour.",
		CSVFile: "weekly_retail_demand.csv",

		FeatureSetName:        "Demand Features v1",
		FeatureSetDescription: "Price and promotion drivers, product category, weather, and week recency.",
		Features: []FeatureSpec{
			cat("product_category"),
			num("base_price"),
			num("discount_percent"),
			num("promo_flag"),
			num("holiday_flag"),
			num("avg_temperature_c"),
			daysSince("days_since_week_start", "week_start_date"),
		},
		TargetColumn: "units_sold",
		ProblemType:  "regression",
	}
}
