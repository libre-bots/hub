from __future__ import annotations

import os

import grpc
import grpc.aio
import pytest

from librebots.hub import connect, reason_of
from librebots.hub.v1 import guilds_pb2, guilds_pb2_grpc, info_pb2, info_pb2_grpc, stats_pb2, stats_pb2_grpc
from librebots.starboard.v1 import starboard_pb2, starboard_pb2_grpc

pytestmark = pytest.mark.e2e

ADDRESS = os.environ.get("HUB_E2E_ADDRESS", "localhost:50051")
TOKEN = "dev-token"
TIMEOUT = 10


async def test_join_and_read_settings() -> None:
    async with connect(ADDRESS, TOKEN, tls=False) as channel:
        stub = guilds_pb2_grpc.GuildServiceStub(channel)
        joined = await stub.GuildJoined(
            guilds_pb2.GuildJoinedRequest(guild_id=8388608, preferred_locale="de", member_count=42), timeout=TIMEOUT
        )
        assert joined.settings.locale == "de"
        read = await stub.GetGuildSettings(guilds_pb2.GetGuildSettingsRequest(guild_id=8388608), timeout=TIMEOUT)
        assert read.settings.locale == "de"


async def test_stats_list_the_bot() -> None:
    async with connect(ADDRESS, TOKEN, tls=False) as channel:
        stub = guilds_pb2_grpc.GuildServiceStub(channel)
        await stub.GuildJoined(
            guilds_pb2.GuildJoinedRequest(guild_id=8388608, preferred_locale="de", member_count=42), timeout=TIMEOUT
        )
        stats = await stats_pb2_grpc.StatsServiceStub(channel).GetStats(stats_pb2.GetStatsRequest(), timeout=TIMEOUT)
    figures = {bot.bot: bot.figures for bot in stats.bots}
    assert "example" in figures
    assert figures["example"].guild_count >= 1


async def test_info_reports_a_version() -> None:
    async with connect(ADDRESS, TOKEN, tls=False) as channel:
        info = await info_pb2_grpc.InfoServiceStub(channel).GetInfo(info_pb2.GetInfoRequest(), timeout=TIMEOUT)
    assert info.version


async def test_reason_crosses_the_wire() -> None:
    async with connect(ADDRESS, TOKEN, tls=False) as channel:
        stub = guilds_pb2_grpc.GuildServiceStub(channel)
        with pytest.raises(grpc.aio.AioRpcError) as raised:
            await stub.GetGuildSettings(guilds_pb2.GetGuildSettingsRequest(guild_id=12582912), timeout=TIMEOUT)
    assert raised.value.code() == grpc.StatusCode.NOT_FOUND
    assert reason_of(raised.value) == "REASON_GUILD_NOT_REGISTERED"


async def test_wrong_token() -> None:
    async with connect(ADDRESS, "nope", tls=False) as channel:
        with pytest.raises(grpc.aio.AioRpcError) as raised:
            await stats_pb2_grpc.StatsServiceStub(channel).GetStats(stats_pb2.GetStatsRequest(), timeout=TIMEOUT)
    assert raised.value.code() == grpc.StatusCode.UNAUTHENTICATED


async def test_starboard_services_are_served_for_the_starboard_bot_only() -> None:
    async with connect(ADDRESS, TOKEN, tls=False) as channel:
        with pytest.raises(grpc.aio.AioRpcError) as raised:
            await starboard_pb2_grpc.ConfigServiceStub(channel).GetConfig(
                starboard_pb2.GetConfigRequest(guild_id=8388608), timeout=TIMEOUT
            )
        assert raised.value.code() == grpc.StatusCode.PERMISSION_DENIED
        with pytest.raises(grpc.aio.AioRpcError) as raised:
            await starboard_pb2_grpc.EntryServiceStub(channel).GetEntry(
                starboard_pb2.GetEntryRequest(guild_id=8388608, message_id=1), timeout=TIMEOUT
            )
        assert raised.value.code() == grpc.StatusCode.PERMISSION_DENIED
