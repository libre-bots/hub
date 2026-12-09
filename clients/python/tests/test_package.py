from __future__ import annotations

import re
import tomllib
from pathlib import Path

from librebots.hub.v1 import stats_pb2_grpc

SRC = Path(__file__).resolve().parents[1] / "src"


def test_grpcio_lower_bound_matches_the_generated_code() -> None:
    pyproject = tomllib.loads((Path(__file__).parents[1] / "pyproject.toml").read_text())
    bounds = [m.group(1) for d in pyproject["project"]["dependencies"] if (m := re.fullmatch(r"grpcio>=(\S+)", d))]
    assert bounds == [stats_pb2_grpc.GRPC_GENERATED_VERSION]


def test_namespace_has_no_init() -> None:
    assert not (SRC / "librebots" / "__init__.py").exists()


def test_hub_package_is_typed() -> None:
    assert (SRC / "librebots" / "hub" / "py.typed").is_file()


def test_starboard_package_is_typed() -> None:
    assert (SRC / "librebots" / "starboard" / "py.typed").is_file()


def test_imports_the_starboard_stubs() -> None:
    from librebots.starboard.v1 import starboard_pb2, starboard_pb2_grpc

    assert starboard_pb2.Action.ACTION_MOVE == 5
    assert starboard_pb2_grpc.ConfigServiceStub
    assert starboard_pb2_grpc.EntryServiceStub


def test_tools_package_is_typed() -> None:
    assert (SRC / "librebots" / "tools" / "py.typed").is_file()


def test_imports_the_tools_stubs() -> None:
    from librebots.tools.v1 import github_pb2, github_pb2_grpc

    assert github_pb2.ConnectionStatus.CONNECTION_STATUS_PAUSED == 3
    assert github_pb2_grpc.GitHubServiceStub
