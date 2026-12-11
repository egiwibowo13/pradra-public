// Package prediction implements the real-time prediction API. P-061 delivers
// the contract-driven layer: a prediction route is generated per deployed
// capability from its input/output contract, registered when a deployment
// becomes running and removed when it stops, with request validation against
// the contract before a request is routed to the inference runtime. The
// inference runtime itself (loading the model, transforming features,
// predicting) arrives in P-062; prediction history in P-063.
//
// See docs/14-model-deployment.md, docs/15-prediction-service.md, and
// docs/22-api-design.md.
package prediction
