package embed

// Document is the text embedded for one FAQ. Saving an article and answering a question use the same model.
func Document(question, answer string) string {
	return question + "\n" + answer
}
