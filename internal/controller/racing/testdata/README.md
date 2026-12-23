# Result files for the tests

- `2019_*.json`: written by Assetto Corsa's own server during real races.
  From `fixtures/results` of
  [assetto-server-manager](https://github.com/JustaPenguin/assetto-server-manager)
  v1.7.9, MIT licence, © Callum Jones / Emperor Servers. Names and Steam IDs were
  replaced by made-up ones, most collision events and the fields that program
  added were removed.
- `acc_race.json`: **made by hand**, not by the game (UNVERIFIED against a
  file of the official server). The format follows two sources: the writer of
  the independent server [accd](https://github.com/renaudallard/assettocorsa_competizione_server)
  (`accd/results.c`, BSD-2-Clause, compared with real files by its author) and
  the public parser acc-results on GitHub.
  The tests also store it as UTF-16, as the game does.
