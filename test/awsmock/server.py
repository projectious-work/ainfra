"""Simulated EC2 and STS API for the lifecycle tests of the AWS template.

moto simulates AWS. This file adds what moto lacks and the tests need: placement
groups, a Debian image, injected faults, and a list of the existing resources.

    uv run python test/awsmock/server.py

prints its address and stops when its standard input closes. Besides the AWS
API it serves:

    GET  /_mock/state    resources that exist now, and the API actions received
    POST /_mock/faults   {"action": "RunInstances", "skip": 1, "times": 1,
                          "status": 500, "code": "InsufficientInstanceCapacity"}
    POST /_mock/withdraw {"image": "ami-0123456789abcdef0"}
"""

import io
import json
import os
import re
import sys
import tempfile
import threading
import uuid
from urllib.parse import parse_qs
from xml.sax.saxutils import escape

IMAGES = {
    "ami-0123456789abcdef0": ("debian-13-amd64-20260101-1", "x86_64"),
    "ami-0123456789abcdef1": ("debian-13-arm64-20260101-1", "arm64"),
    "ami-0123456789abcdef2": ("debian-12-amd64-20260101-1", "x86_64"),
}
DEBIAN_ACCOUNT = "136693071363"
ACCOUNT, REGION = "123456789012", "eu-central-1"


def write_images(path: str) -> None:
    """Write the image catalog that moto loads when it is imported."""
    images = [{
        "ami_id": image_id, "name": name, "architecture": architecture,
        "description": "Debian 13", "owner_id": DEBIAN_ACCOUNT,
        "public": True, "virtualization_type": "hvm", "hypervisor": "xen",
        "root_device_type": "ebs", "root_device_name": "/dev/xvda",
        "state": "available", "sriov": "simple",
    } for image_id, (name, architecture) in IMAGES.items()]
    with open(path, "w", encoding="utf-8") as file:
        json.dump(images, file)


with tempfile.TemporaryDirectory() as directory:
    os.environ["MOTO_AMIS_PATH"] = os.path.join(directory, "images.json")
    write_images(os.environ["MOTO_AMIS_PATH"])
    from moto.ec2.exceptions import EC2ClientError
    from moto.ec2.models import ec2_backends
    from moto.ec2.responses import EC2Response
    from moto.moto_server.werkzeug_app import (
        DomainDispatcherApplication,
        create_backend_app,
    )
    from werkzeug.serving import WSGIRequestHandler, make_server

XMLNS = "http://ec2.amazonaws.com/doc/2016-11-15/"
placement_groups: dict[str, dict] = {}


def reply(action: str, body: str) -> str:
    """Return an EC2 response document."""
    return (f'<{action}Response xmlns="{XMLNS}">'
            f"<requestId>{uuid.uuid4()}</requestId>{body}</{action}Response>")


def render(group: dict) -> str:
    """Return the XML of one placement group."""
    fields = "".join(f"<{name}>{escape(group[name])}</{name}>" for name in
                     ("groupName", "groupId", "groupArn", "state", "strategy"))
    tags = "".join(f"<item><key>{escape(key)}</key>"
                   f"<value>{escape(value)}</value></item>"
                   for key, value in group["tags"].items())
    return f"{fields}<tagSet>{tags}</tagSet>"


def require_group(name: str) -> None:
    """Fail like EC2 when the placement group does not exist."""
    if name not in placement_groups:
        raise EC2ClientError("InvalidPlacementGroup.Unknown",
                             f"The Placement Group '{name}' is unknown.")


def create_placement_group(self) -> str:
    """Implement CreatePlacementGroup."""
    name = self._get_param("GroupName")
    tags = self._parse_tag_specification().get("placement-group", {})
    placement_groups[name] = {
        "groupName": name, "groupId": f"pg-{uuid.uuid4().hex[:17]}",
        "groupArn": f"arn:aws:ec2:{REGION}:{ACCOUNT}:placement-group/{name}",
        "state": "available", "strategy": self._get_param("Strategy"),
        "tags": tags,
    }
    return reply("CreatePlacementGroup",
                 f"<placementGroup>{render(placement_groups[name])}"
                 "</placementGroup>")


def describe_placement_groups(self) -> str:
    """Implement DescribePlacementGroups with the name filter only."""
    names = [values[0] for key, values in self.querystring.items()
             if re.fullmatch(r"GroupName\.\d+", key)]
    for name in names:
        require_group(name)
    items = "".join(f"<item>{render(group)}</item>"
                    for name, group in placement_groups.items()
                    if not names or name in names)
    return reply("DescribePlacementGroups",
                 f"<placementGroupSet>{items}</placementGroupSet>")


def delete_placement_group(self) -> str:
    """Implement DeletePlacementGroup."""
    name = self._get_param("GroupName")
    require_group(name)
    del placement_groups[name]
    return reply("DeletePlacementGroup", "<return>true</return>")


moto_run_instances = EC2Response.run_instances


def run_instances(self):
    """Record the placement group, which moto ignores."""
    name = self._get_param("Placement.GroupName")
    if name:
        require_group(name)
    result = moto_run_instances(self)
    for instance in result.result.instances:
        instance.placement.group_name = name or ""
    return result


EC2Response.run_instances = run_instances
EC2Response.create_placement_group = create_placement_group
EC2Response.describe_placement_groups = describe_placement_groups
EC2Response.delete_placement_group = delete_placement_group


def existing() -> dict[str, dict]:
    """Return every existing resource by type, with its tags.

    Network interfaces are missing: AWS deletes the interface of a server with
    the server, but moto keeps it.
    """
    backend = ec2_backends[ACCOUNT][REGION]
    instances = {instance.id: instance for reservation
                 in backend.reservations.values()
                 for instance in reservation.instances
                 if instance.state != "terminated"}
    groups = {group.id: group for by_name in backend.groups.values()
              for group in by_name.values()}
    found = {
        "instances": instances, "volumes": backend.volumes,
        "vpcs": backend.vpcs, "security_groups": groups,
        "subnets": {name: subnet for zone in backend.subnets.values()
                    for name, subnet in zone.items()},
        "route_tables": backend.route_tables,
        "internet_gateways": backend.internet_gateways,
    }
    resources = {kind: {name: dict(backend.tags.get(name, {}))
                        for name in items} for kind, items in found.items()}
    resources["placement_groups"] = {
        group["groupId"]: group["tags"] for group in placement_groups.values()}
    return resources


class Application:
    """Serve the AWS API with injected faults and an inspection endpoint."""

    def __init__(self) -> None:
        self.aws = DomainDispatcherApplication(create_backend_app)
        self.initial = existing()
        self.actions: set[str] = set()
        self.faults: list[dict] = []
        self.lock = threading.Lock()

    def state(self) -> dict:
        """Return what was created since the start and still exists."""
        return {
            "actions": sorted(self.actions),
            "resources": {
                kind: {name: tags for name, tags in items.items()
                       if name not in self.initial[kind]}
                for kind, items in existing().items()},
        }

    def fault(self, action: str) -> dict | None:
        """Return the fault that hits this call, if any."""
        with self.lock:
            for fault in self.faults:
                if fault["action"] != action:
                    continue
                if fault.get("skip", 0) > 0:
                    fault["skip"] -= 1
                elif fault.get("times", 1) > 0:
                    fault["times"] = fault.get("times", 1) - 1
                    return fault
        return None

    def __call__(self, environ, start_response):
        path = environ["PATH_INFO"]
        length = int(environ.get("CONTENT_LENGTH") or 0)
        body = environ["wsgi.input"].read(length)
        if path == "/_mock/state":
            start_response("200 OK", [("Content-Type", "application/json")])
            return [json.dumps(self.state()).encode()]
        if path == "/_mock/faults":
            self.faults.append(json.loads(body))
            start_response("204 No Content", [])
            return []
        if path == "/_mock/withdraw":
            del ec2_backends[ACCOUNT][REGION].amis[json.loads(body)["image"]]
            start_response("204 No Content", [])
            return []
        action = parse_qs(body.decode()).get("Action", [""])[0]
        self.actions.add(action)
        if fault := self.fault(action):
            start_response(f"{fault['status']} Fault",
                           [("Content-Type", "text/xml")])
            return [(f"<Response><Errors><Error><Code>{fault['code']}</Code>"
                     "<Message>Injected fault.</Message></Error></Errors>"
                     "<RequestID>mock</RequestID></Response>").encode()]
        environ["wsgi.input"] = io.BytesIO(body)
        return self.aws(environ, start_response)


class QuietHandler(WSGIRequestHandler):
    """Do not log each request."""

    def log_request(self, *_args) -> None:
        """Drop the message."""


def main() -> None:
    """Serve until the standard input closes."""
    server = make_server("127.0.0.1", 0, Application(), threaded=True,
                         request_handler=QuietHandler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    print(f"http://127.0.0.1:{server.server_port}", flush=True)
    sys.stdin.read()


if __name__ == "__main__":
    main()
