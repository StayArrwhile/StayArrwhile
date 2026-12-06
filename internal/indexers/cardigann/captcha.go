package cardigann

// captchaShown is the sign-in's captcha, which StayArrwhile never answers:
// the owner signs in in their browser and pastes the site's cookie. A site
// may show it on the sign-in page, or only in its answer to a sign-in
// (after a refused password, or when it suspects a script), so both pages
// are read. That answer used to read as a refused password.
func (e *Engine) captchaShown(doc *Node) error {
	c := e.Def.Login.Captcha
	if c == nil || doc == nil {
		return nil
	}
	sel := c.Selector
	if sel == "" {
		sel = "img[src*=captcha]"
	}
	if s, err := Compile(sel); err == nil && s.First(doc) != nil {
		return &LoginError{Reason: "captcha", Msg: e.Name + " asks for a captcha at sign-in, which StayArrwhile can't answer: sign in in your browser and paste the site's cookie into its settings"}
	}
	return nil
}
