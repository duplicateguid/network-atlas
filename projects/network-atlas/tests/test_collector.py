from network_atlas.collector import private_network


def test_private_network_accepts_only_rfc1918_ipv4():
    assert private_network("192.168.4.0/22")
    assert private_network("10.20.30.0/24")
    assert private_network("172.16.0.0/16")
    assert not private_network("172.32.0.0/16")
    assert not private_network("8.8.8.0/24")
    assert not private_network("fdb3::/64")
    assert not private_network("not-a-network")
