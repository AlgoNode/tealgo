from algopy import ARC4Contract, String, TemplateVar, arc4, log


class Worded(ARC4Contract):
    """No command line of PuyaPy can give this template a value."""

    @arc4.abimethod(create="require")
    def start(self) -> None:
        log(TemplateVar[String]("GREETING"))

    @arc4.abimethod
    def join(self, name: String) -> String:
        return TemplateVar[String]("GREETING") + TemplateVar[String]("BETWEEN", prefix="MY_") + name
