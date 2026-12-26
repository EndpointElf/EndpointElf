package ext

type Inst struct {
	Name string `json:"name"`
}

var PkgName = "frompkg"

var PkgInst = Inst{Name: "pkg"}

const Zero = 0

const CFalse = false
