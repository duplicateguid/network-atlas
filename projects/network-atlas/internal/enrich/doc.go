// Package enrich decides which devices a model is asked about, what a request
// says about them and which parts of an answer are kept.
//
// A Queue implements model.EnrichQueue. It shapes requests as
// model.EnrichDevice prescribes, passes them to a model.Enricher and stores
// what comes back as suggested facts. An Enricher that talks to a CLI asks for
// AnswerSchema and reads the output with DecodeAnswers.
package enrich
