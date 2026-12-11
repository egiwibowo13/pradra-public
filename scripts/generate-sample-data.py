#!/usr/bin/env python3
"""Generate the P-018 onboarding sample datasets (deterministic, stdlib-only).

Writes three CSVs to assets/sample-data/:

  customer_churn.csv           800 rows  classification (churn_label, ~25% positive)
  machine_sensor_readings.csv 1000 rows  classification (failure_within_30d, ~18% positive)
  weekly_retail_demand.csv     750 rows  regression     (units_sold)

The data is synthetic but *causally structured*: each target is sampled from a
probability (or demand formula) computed from the feature values plus noise, so
a gradient-boosting model finds real signal. Validated on a 25% holdout with
sklearn HistGradientBoosting (proxy for the platform's default LightGBM):
churn AUC 0.83 / accuracy 0.79 (pos rate 24%), failure AUC 0.85 / accuracy 0.83
(pos rate 21%), demand R^2 0.96 — see plans/P-018-onboarding-templates.md
Status Log. A few values are deliberately missing (average_order_value) to
exercise dataset validation stats.

All dates are anchored to ANCHOR (fixed, not "now") so the committed files are
reproducible: rerunning this script reproduces byte-identical output.

Usage: python3 scripts/generate-sample-data.py
"""

import csv
import math
import os
import random
from datetime import date, datetime, timedelta

ANCHOR = date(2026, 7, 1)  # fixed "today" for all recency-style columns
OUT_DIR = os.path.join(os.path.dirname(__file__), "..", "assets", "sample-data")


def sigmoid(z: float) -> float:
    return 1.0 / (1.0 + math.exp(-z))


# ---------------------------------------------------------------------------
# 1. Customer churn — subscription business (Customer Intelligence)
# ---------------------------------------------------------------------------
# Churn drivers: short tenure, high monthly charge, long inactivity, low
# purchase frequency. total_charges is tenure*monthly + noise (a realistic
# derived column the feature-set step can discuss).

def gen_churn(path: str, rows: int = 800) -> None:
    rng = random.Random(42)
    with open(path, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow([
            "customer_id", "tenure_months", "monthly_charges", "total_charges",
            "last_login_date", "signup_timestamp", "total_transactions",
            "average_order_value", "churn_label",
        ])
        for i in range(1, rows + 1):
            # Tenure: a newer-customer cluster plus a loyal long-tenure cluster.
            if rng.random() < 0.55:
                tenure = max(1, min(72, int(1 + rng.expovariate(1 / 10))))
            else:
                tenure = rng.randint(12, 72)

            tier = rng.choices(("basic", "standard", "premium"), (0.40, 0.35, 0.25))[0]
            lo, hi = {"basic": (22, 45), "standard": (52, 82), "premium": (85, 118)}[tier]
            monthly = round(rng.uniform(lo, hi), 2)
            total = round(max(monthly, tenure * monthly * (1 + rng.gauss(0, 0.04))), 2)

            days_since_login = min(180, int(rng.expovariate(1 / 18)))
            tx_rate = rng.uniform(0.6, 2.4)  # purchases per month
            transactions = max(0, int(tenure * tx_rate + rng.gauss(0, 2)))
            aov = round(rng.lognormvariate(3.4, 0.35), 2)

            signup_dt = datetime.combine(
                ANCHOR - timedelta(days=int(tenure * 30.44) + rng.randint(0, 27)),
                datetime.min.time(),
            ) + timedelta(hours=rng.randint(7, 21), minutes=rng.randint(0, 59))
            last_login = ANCHOR - timedelta(days=days_since_login)

            z = (
                -1.20
                - 0.090 * (tenure - 18)
                + 0.025 * (monthly - 65)
                + 0.060 * (days_since_login - 18)
                - 1.10 * (tx_rate - 1.5)
                + rng.gauss(0, 0.30)
            )
            churn = 1 if rng.random() < sigmoid(z) else 0

            # ~3% missing purchase value: exercises validation stats.
            aov_cell = "" if rng.random() < 0.03 else f"{aov:.2f}"

            w.writerow([
                f"CUST-{i:04d}", tenure, f"{monthly:.2f}", f"{total:.2f}",
                last_login.isoformat(),
                signup_dt.strftime("%Y-%m-%dT%H:%M:%SZ"),
                transactions, aov_cell, churn,
            ])


# ---------------------------------------------------------------------------
# 2. Machine sensor readings — predictive maintenance (Asset Intelligence)
# ---------------------------------------------------------------------------
# Failure drivers: high vibration, running hot relative to the machine type's
# baseline, long time since maintenance, sustained high load, high total hours.

MACHINE_BASE = {
    # type: (temp_base_c, pressure_base_bar)
    "pump": (64.0, 6.5),
    "compressor": (78.0, 9.5),
    "conveyor": (54.0, 2.4),
}


def gen_maintenance(path: str, rows: int = 1000) -> None:
    rng = random.Random(1337)
    with open(path, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow([
            "machine_id", "machine_type", "operating_hours", "temperature_c",
            "vibration_mm_s", "pressure_bar", "load_percent",
            "last_maintenance_date", "failure_within_30d",
        ])
        for i in range(1, rows + 1):
            mtype = rng.choices(("pump", "compressor", "conveyor"), (0.40, 0.35, 0.25))[0]
            temp_base, pressure_base = MACHINE_BASE[mtype]

            hours = rng.randint(500, 42000)
            load = round(rng.uniform(30, 98), 1)
            days_since_maint = min(365, int(rng.expovariate(1 / 55)))

            temp = round(
                temp_base + 0.12 * (load - 60) + 0.00008 * hours + rng.gauss(0, 3.5), 1
            )
            vib = round(
                max(
                    0.3,
                    (1.8 + 0.00005 * hours + 0.010 * days_since_maint + 0.012 * (load - 60))
                    * rng.lognormvariate(0, 0.28),
                ),
                2,
            )
            pressure = round(pressure_base * (1 + rng.gauss(0, 0.06)), 2)

            z = (
                -2.20
                + 0.85 * (vib - 3.2)
                + 0.110 * (temp - temp_base - 4)
                + 0.020 * (days_since_maint - 55)
                + 0.015 * (load - 65)
                + rng.gauss(0, 0.30)
            )
            failure = 1 if rng.random() < sigmoid(z) else 0

            w.writerow([
                f"MCH-{i:04d}", mtype, hours, f"{temp:.1f}", f"{vib:.2f}",
                f"{pressure:.2f}", f"{load:.1f}",
                (ANCHOR - timedelta(days=days_since_maint)).isoformat(),
                failure,
            ])


# ---------------------------------------------------------------------------
# 3. Weekly retail demand — demand planning (Retail Intelligence)
# ---------------------------------------------------------------------------
# 5 stores x 5 categories x 30 weeks = 750 rows. Demand = category base
# x store size x seasonality x price elasticity x promo/holiday uplift x noise.

STORES = {"ST-01": 1.00, "ST-02": 1.35, "ST-03": 0.80, "ST-04": 1.15, "ST-05": 0.65}

CATEGORIES = {
    # name: (base_units, ref_price, price_elasticity, holiday_uplift)
    "grocery": (420, 4.50, 0.8, 1.30),
    "electronics": (45, 349.00, 1.6, 1.50),
    "apparel": (120, 39.00, 1.3, 1.15),
    "home_goods": (85, 62.00, 1.1, 1.15),
    "toys": (70, 24.00, 1.4, 1.90),
}

# 30 consecutive Mondays: 2025-12-01 .. 2026-06-22.
WEEKS = [date(2025, 12, 1) + timedelta(weeks=k) for k in range(30)]
# Weeks containing Christmas / New Year / Eid al-Fitr 2026.
HOLIDAY_WEEKS = {date(2025, 12, 22), date(2025, 12, 29), date(2026, 3, 16)}


def gen_demand(path: str) -> None:
    rng = random.Random(2026)
    with open(path, "w", newline="") as f:
        w = csv.writer(f)
        w.writerow([
            "store_id", "product_category", "week_start_date", "base_price",
            "discount_percent", "promo_flag", "holiday_flag",
            "avg_temperature_c", "units_sold",
        ])
        for week in WEEKS:
            # Simple northern-seasonal temperature: cold Dec, warm Jun.
            doy = week.timetuple().tm_yday
            temp = round(17 - 14 * math.cos(2 * math.pi * (doy - 15) / 365) + rng.gauss(0, 2), 1)
            holiday = 1 if week in HOLIDAY_WEEKS else 0
            for store, store_mult in STORES.items():
                for cat, (base_units, ref_price, elast, holiday_up) in CATEGORIES.items():
                    price = round(ref_price * (1 + rng.gauss(0, 0.05)), 2)
                    disc = rng.choices((0, 5, 10, 20, 30), (0.55, 0.15, 0.15, 0.10, 0.05))[0]
                    promo = 1 if (disc >= 10 or (disc == 5 and rng.random() < 0.3)) else 0

                    eff_price = price * (1 - disc / 100)
                    demand = base_units * store_mult
                    demand *= (eff_price / ref_price) ** (-elast)
                    if promo:
                        demand *= 1.12  # in-store display effect on top of the price cut
                    if holiday:
                        demand *= holiday_up
                    if cat == "apparel":  # mild weather sells apparel
                        demand *= 1 + 0.006 * (temp - 12)
                    if cat == "grocery" and temp > 24:  # summer grocery bump
                        demand *= 1.06
                    demand *= rng.lognormvariate(0, 0.10)

                    w.writerow([
                        store, cat, week.isoformat(), f"{price:.2f}", disc,
                        promo, holiday, f"{temp:.1f}", max(0, int(round(demand))),
                    ])


def main() -> None:
    os.makedirs(OUT_DIR, exist_ok=True)
    jobs = (
        ("customer_churn.csv", lambda p: gen_churn(p)),
        ("machine_sensor_readings.csv", lambda p: gen_maintenance(p)),
        ("weekly_retail_demand.csv", lambda p: gen_demand(p)),
    )
    for name, fn in jobs:
        path = os.path.normpath(os.path.join(OUT_DIR, name))
        fn(path)
        with open(path) as f:
            n = sum(1 for _ in f) - 1
        print(f"wrote {path} ({n} rows)")


if __name__ == "__main__":
    main()
