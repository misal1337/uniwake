# Another core module Git for Windows' Perl leaves out: IPC::Cmd only asks it whether a file can run.
package ExtUtils::MakeMaker;
our $VERSION = '7.70';
sub import { }
package MM;
sub maybe_command { my ($self, $file) = @_; return (-x $file && !-d $file) ? $file : undef }
1;
