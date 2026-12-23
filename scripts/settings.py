# Run by scripts/up.sh through `ak shell`. Applies blueprints/frict-demo.yaml once the worker has
# applied the default blueprints it builds on, and sets what blueprints can't. The worker applies
# a default whose file changed (fresh install, Authentik upgrade) on its own, from a queue; after
# ours, that would undo what ours overrides (the sign-in title).
import sys
import time

from authentik.admin.models import SystemSettings
from authentik.blueprints.models import BlueprintInstance
from authentik.blueprints.v1.hash import blueprint_hash
from authentik.blueprints.v1.importer import Importer
from authentik.blueprints.v1.tasks import apply_blueprint, blueprints_discovery
from authentik.core.apps import AppAccessWithoutBindings
from authentik.tasks.models import Task
from django_dramatiq_postgres.models import TaskState

PATH = "frict-demo/frict-demo.yaml"


def pending(importer):
    """What the worker has yet to do before ours applies last: queued or running blueprint tasks,
    and paths of the blueprints ours meta-applies that it hasn't applied at their current file."""
    todo = list(
        Task.objects.filter(actor_name__in=[apply_blueprint.actor_name, blueprints_discovery.actor_name])
        .exclude(state__in=[TaskState.DONE, TaskState.REJECTED])
        .values_list("actor_name", flat=True)
    )
    for entry in importer.blueprint.entries:
        if entry.model != "authentik_blueprints.metaapplyblueprint":
            continue
        path = entry.attrs["identifiers"]["path"]
        instance = BlueprintInstance.objects.filter(path=path).first()
        if not instance or instance.last_applied_hash != blueprint_hash(instance.retrieve()):
            todo.append(path)
    return todo


deadline = time.monotonic() + 300
while True:
    importer = Importer.from_string(BlueprintInstance(path=PATH).retrieve())
    valid, logs = importer.validate()
    waiting = pending(importer)
    if valid and not waiting and importer.apply():
        print(f"applied {PATH}")
        break
    if time.monotonic() > deadline:
        for log in logs:
            print(f"{log.logger}: {log.event}: {log.attributes}", file=sys.stderr)
        sys.exit(f"{PATH} did not apply within 300 s; worker still has {waiting}")
    time.sleep(5)

AppAccessWithoutBindings.set(False)
print("core_default_app_access:", AppAccessWithoutBindings.get())
if AppAccessWithoutBindings.get() is not False:
    sys.exit("could not turn off application access without bindings")

# Under every sign-in and sign-up screen. A name is sanitized HTML; with a null href it is shown
# as is.
FOOTER_LINKS = [
    {"name": 'A public demo of Frict, push sign-in for Authentik. <a href="/about/">What is this?</a>', "href": None},
]
if SystemSettings.objects.update(footer_links=FOOTER_LINKS) != 1:
    sys.exit("no system settings row to set footer_links on")
print("footer_links:", SystemSettings.objects.get().footer_links)
