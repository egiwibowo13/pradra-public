# Feature sets

Raw data is rarely in the shape a model wants. A **feature set** is a
versioned, model-ready view derived from a [dataset](20-datasets.md) version:
the specific columns the model will learn from, any derived values, and — for
supervised capabilities — the **target** you are predicting.

## The one property that matters most

> The **same** feature definition is used when the model is trained **and**
> when it makes a live prediction.

This prevents *training-serving skew* — the subtle, painful bug where a model
performs well in testing but poorly in production because the data was
prepared differently in each place. In Pradra Studio that cannot happen: the
definition travels with the model, and the platform replays it identically on
every prediction request.

## Derived features

Feature sets can include **derived features** — values computed from your raw
inputs by a safe, restricted expression. The classic example:

```
days_since(last_service_date)
```

Two things make this trustworthy:

- **Consistent math.** The same expression, the same date handling, at
  training time and at serving time.
- **A sensible clock.** When the platform *materializes* training data, "days
  since" is measured from the dataset version's creation — frozen, so training
  is reproducible. When a *live prediction* arrives, it is measured from *now*
  — because that is what the question means in production. This asymmetry is
  deliberate and is handled for you.

Expressions are limited to arithmetic and date helpers by design: they run on
the live prediction path, so they must be fast and safe.

## Working with feature sets in the Studio

1. Open a dataset's detail page and define a feature set on one of its
   versions: pick the input columns, add derived features, and (for supervised
   types) choose the target column.
2. Validation checks that every referenced column exists and that expressions
   parse. A feature set that passes becomes a **version** — immutable, like
   everything else.
3. When you [train](30-training.md), you point the run at a dataset version
   *and* a feature set version. The pair is recorded on the experiment, so any
   model can be traced to exactly the features it learned from.
4. Iterating on features means creating the next feature set version — models
   trained on the old one are untouched.

A feature set moves through: **Defined → Validated → Versioned → Deprecated**.

## A safety net you get for free

Before a deployment starts, the platform cross-checks the capability's
[contract](11-capabilities.md) against the feature set: every raw column a
derived feature reads must be declared as an input. If a column is missing,
the deployment refuses to start with a clear message — instead of silently
serving a model whose "days since last service" is always the same fallback
number.

## Next

- Put the features to work: [Training](30-training.md).
- Automate the raw data: [Connectors](22-connectors.md).
