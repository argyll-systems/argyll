package predicates

//argyll:step one
//argyll:predicate argyll:active
func One() {}

//argyll:step two
//argyll:predicate ready && count > 0
func Two() {}

//argyll:step three
//argyll:predicate argyll:status == "a:b"
func Three() {}

//argyll:step four
//argyll:predicate status == "a:b"
func Four() {}
