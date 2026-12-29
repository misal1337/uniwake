# Git for Windows' Perl leaves out this core module, which OpenSSL's Configure loads (through
# IPC::Cmd) only to word error messages. This stand-in returns the message with its arguments.
package Locale::Maketext::Simple;
use strict;
sub import {
    my $to = caller;
    no strict 'refs';
    *{"${to}::loc"} = sub { my ($s, @a) = @_; $s =~ s/[%_](\d+)/defined $a[$1-1] ? $a[$1-1] : ''/ge; $s };
    *{"${to}::loc_lang"} = sub { 1 };
}
1;
