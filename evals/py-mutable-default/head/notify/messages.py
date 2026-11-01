"""Builds the notification messages the mailer sends."""

from dataclasses import dataclass, field


@dataclass
class Message:
    recipient: str
    subject: str
    body: str
    tags: list[str] = field(default_factory=list)


def welcome(recipient: str) -> Message:
    """The message sent once, right after sign-up."""
    return Message(recipient, "Welcome", "Thanks for signing up.", ["onboarding"])


def reminder(recipient: str, due: str, tags: list[str] = []) -> Message:
    """A payment reminder. tags are extra labels for the mailer's reporting."""
    tags.append("billing")
    return Message(recipient, "Payment due", f"Your invoice is due on {due}.", tags)


def render(message: Message) -> str:
    """The plain-text email, with tags in a header the mailer strips before sending."""
    lines = [
        f"To: {message.recipient}",
        f"Subject: {message.subject}",
        f"X-Tags: {','.join(message.tags)}",
        "",
        message.body,
    ]
    return "\n".join(lines) + "\n"
