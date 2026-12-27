// Widget "bookstack" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	total := func(key, label string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: []string{key}, Path: "total"}
	}
	register(&Def{
		Slug: "bookstack", Name: "BookStack", Own: true, Apps: []string{"bookstack"}, Upstream: "Rackward",
		Auth: Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "Token ", Join: []string{"token_id", ":", "token_secret"}},
		Inputs: []Input{required(Input{Name: "token_id", Label: "Token ID", Type: "text"}),
			required(Input{Name: "token_secret", Label: "Token secret", Type: "password", Secret: true})},
		Endpoints: []Endpoint{{Name: "books", Path: "/api/books?count=1"}, {Name: "pages", Path: "/api/pages?count=1"},
			{Name: "shelves", Path: "/api/shelves?count=1"}, {Name: "chapters", Path: "/api/chapters?count=1"}},
		Fields: []Field{total("shelves", "Shelves", true), total("books", "Books", true), total("pages", "Pages", true), total("chapters", "Chapters", false)},
		Guide: simpleGuide("BookStack", "BookStack's address and an API token (its ID and its secret).",
			[]string{"In BookStack make a role with only Access system API and View all on shelves, books, chapters and pages, and a user with that role.",
				"Edit that user → API Tokens → Create Token, and copy both parts."},
			"HTTP 403: the user's role lacks Access system API.", "Fewer pages than expected: the count is what this user may see."),
	})
}
