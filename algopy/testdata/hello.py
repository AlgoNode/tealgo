from algopy import ARC4Contract, String, arc4


class Hello(ARC4Contract):
    """Greets whoever calls it."""

    @arc4.abimethod
    def hello(self, name: String) -> String:
        """Answer with a greeting."""
        return "Hello, " + name
