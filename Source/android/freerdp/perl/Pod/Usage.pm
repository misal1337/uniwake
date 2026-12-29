# Also left out of Git for Windows' Perl; OpenSSL's scripts use it only to print their help.
package Pod::Usage;
use strict;
sub import { my $to = caller; no strict 'refs'; *{"${to}::pod2usage"} = sub { die "usage error: @_\n" }; }
1;
